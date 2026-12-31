package emu

import (
	"context"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"vcpp-emulator/internal/logger"
	"vcpp-emulator/internal/store"
	"vcpp-emulator/internal/ykc"
)

// 流程超时与重试策略
const (
	dialTimeout     = 5 * time.Second
	writeTimeout    = 5 * time.Second
	loginTimeout    = 10 * time.Second
	startAckTimeout = 30 * time.Second
	tradeAckTimeout = 5 * time.Second
	tradeMaxRetry   = 3
	tradeRetryAfter = 30 * time.Second
	tickInterval    = 1 * time.Second
	bmsPeriod       = 15 * time.Second // 充电过程 BMS 帧（0x23/0x25）上送周期
	eventChanSize   = 256
	cmdChanSize     = 32
	readBufSize     = 4096
)

// defaultReconnectSec 断线自动重连的默认间隔（配置缺省或越界时使用）
const defaultReconnectSec = 30

// cmdKind 外部指令类型
type cmdKind int

const (
	cmdStart cmdKind = iota
	cmdStop
	cmdPlug
	cmdUnplug
	cmdFault
	cmdClearFault
)

// command 外部指令
type command struct {
	kind cmdKind
	req  StartRequest
	gun  int
}

// gun 单枪运行状态
type gun struct {
	no            byte
	status        string
	plugged       bool
	session       *Session
	lastResult    *Session // 最近一次充电的结算快照，会话释放后仍可展示
	lastHeartbeat time.Time
	lastRealTime  time.Time
	lastBms       time.Time
	maxVoltage    float64
	maxCurrent    float64
	qrCode        string // 平台按枪下发的完整二维码内容（0x9C/0x9E），空则回退前缀拼接
	dirty         bool   // 状态变位，需要立即上送实时数据
}

// Pile 单个充电桩模拟器：一条 TCP 连接 + 多把枪
type Pile struct {
	cfg    store.PileConfig
	server store.ServerConfig
	spec   *ykc.Spec
	log    *logger.Bus

	mu          sync.Mutex
	status      string
	lastError   string
	loggedIn    bool
	connected   bool // 已建立 TCP 连接，供退出时统计与销毁
	sentFrames  int64
	recvFrames  int64
	billing     *ykc.BillingModel
	connectedAt *time.Time
	qrPrefix    string // 平台下发的二维码前缀（不含桩号/枪号），断线后清空
	qrFormat    byte   // 0xF0 二维码格式：0x00 前缀+桩编号；0x01 前缀+桩编号+枪编号
	guns        []*gun

	// 以下字段仅由运行协程访问
	conn   net.Conn
	seq    uint16
	events chan ykc.Frame
	cmds   chan command

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	notify func()
}

// NewPile 创建充电桩模拟器，notify 用于状态变更时通知上层刷新界面
func NewPile(cfg store.PileConfig, server store.ServerConfig, log *logger.Bus, notify func()) *Pile {
	spec := ykc.GetSpec(ykc.VersionCode(server.Version))
	if notify == nil {
		notify = func() {}
	}
	p := &Pile{
		cfg:    cfg,
		server: server,
		spec:   spec,
		log:    log,
		status: StatusOffline,
		events: make(chan ykc.Frame, eventChanSize),
		cmds:   make(chan command, cmdChanSize),
		notify: notify,
	}
	p.initGuns()
	return p
}

func (p *Pile) initGuns() {
	count := p.cfg.GunCount
	if count <= 0 {
		count = 1
	}
	if count > 16 {
		count = 16
	}
	// 直流桩 400V 平台 / 交流桩 220V
	maxVoltage, maxCurrent := 440.0, 250.0
	if p.cfg.PileType == 1 {
		maxVoltage, maxCurrent = 220.0, 32.0
	}
	p.guns = make([]*gun, 0, count)
	for i := 0; i < count; i++ {
		p.guns = append(p.guns, &gun{
			no:         byte(i + 1),
			status:     GunIdle,
			maxVoltage: maxVoltage,
			maxCurrent: maxCurrent,
		})
	}
}

// Addr 连接地址
func (p *Pile) Addr() string {
	return net.JoinHostPort(p.server.Host, strconv.Itoa(p.server.Port))
}

// Start 启动桩（建立连接并进入事件循环）
func (p *Pile) Start(appCfg store.AppConfig) {
	p.mu.Lock()
	if p.cancel != nil {
		p.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.ctx, p.cancel = ctx, cancel
	p.status = StatusConnecting
	p.loggedIn = false
	p.lastError = ""
	p.mu.Unlock()

	p.wg.Add(1)
	go p.run(ctx, appCfg)
}

// Stop 停止桩（断开连接并释放协程）
func (p *Pile) Stop() {
	p.mu.Lock()
	cancel := p.cancel
	p.cancel = nil
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	p.wg.Wait()
	p.mu.Lock()
	p.status = StatusOffline
	p.loggedIn = false
	p.connected = false
	p.connectedAt = nil
	p.resetStateLocked()
	p.mu.Unlock()
}

// resetStateLocked 复位模拟器状态：清空各枪充电会话与结算快照，恢复空闲未插枪，
// 并清空平台下发的二维码前缀与枪二维码。调用方需持有 p.mu。
func (p *Pile) resetStateLocked() {
	for _, g := range p.guns {
		g.session = nil
		g.lastResult = nil
		g.status = GunIdle
		g.plugged = false
		g.dirty = false
	}
	p.clearQrLocked()
}

// IsConnected 是否已建立 TCP 连接
func (p *Pile) IsConnected() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connected
}

// IsRunning 是否在运行
func (p *Pile) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cancel != nil
}

// Submit 提交外部指令（非阻塞，队列满时丢弃）
func (p *Pile) Submit(c command) bool {
	select {
	case p.cmds <- c:
		return true
	default:
		return false
	}
}

// ---------------- 运行主循环 ----------------

func (p *Pile) run(ctx context.Context, appCfg store.AppConfig) {
	defer p.wg.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		serveCtx, serveCancel := context.WithCancel(ctx)
		p.serveOnce(serveCtx, appCfg)
		serveCancel()

		if ctx.Err() != nil {
			return
		}
		if !appCfg.AutoReconnect {
			p.setState(StatusOffline, "连接已断开")
			return
		}
		p.setState(StatusConnecting, "等待重连")
		wait := time.Duration(appCfg.ReconnectSec) * time.Second
		if wait <= 0 {
			wait = defaultReconnectSec * time.Second
		}
		p.log.Infof("桩 %s 连接中断，%.0f 秒后自动重连 %s", p.cfg.PileNo, wait.Seconds(), p.Addr())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// serveOnce 完成一次「连接 → 登录 → 业务交互」，返回时连接必然已关闭
func (p *Pile) serveOnce(ctx context.Context, appCfg store.AppConfig) {
	addr := p.Addr()
	p.log.Infof("桩 %s 正在连接 %s（%s）", p.cfg.PileNo, addr, p.spec.Desc)

	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		p.log.Errorf("桩 %s 连接失败: %v", p.cfg.PileNo, err)
		p.setState(StatusError, err.Error())
		return
	}
	p.conn = conn
	now := time.Now()
	p.mu.Lock()
	p.connected = true
	p.connectedAt = &now
	p.mu.Unlock()

	// 读协程：只负责拆帧与投递，保障退出时不会泄漏
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		p.readLoop(ctx, conn)
	}()

	// 退出前确保连接与读协程完全释放
	defer func() {
		_ = conn.Close()
		<-readDone
		p.conn = nil
		p.mu.Lock()
		p.loggedIn = false
		p.connected = false
		p.connectedAt = nil
		p.resetStateLocked()
		p.mu.Unlock()
		p.log.Infof("桩 %s 连接已断开并已复位枪状态 %s", p.cfg.PileNo, addr)
	}()

	if !p.login(ctx) {
		return
	}
	p.setState(StatusOnline, "")
	p.log.Infof("桩 %s 登录成功，枪数量 %d", p.cfg.PileNo, len(p.guns))
	p.serveLoop(ctx, appCfg)
}

// readLoop 读取 TCP 数据并拆帧投递到事件队列
func (p *Pile) readLoop(ctx context.Context, conn net.Conn) {
	reader := ykc.NewFrameReader(p.spec)
	buf := make([]byte, readBufSize)
	for {
		if ctx.Err() != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		n, err := conn.Read(buf)
		if n > 0 {
			frames, _ := reader.Feed(buf[:n])
			for _, f := range frames {
				p.recvFrames++
				p.pushEvent(f)
			}
		}
		if err == nil {
			continue
		}
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		// 连接关闭或异常：清空缓冲，结束读协程
		reader.Reset()
		return
	}
}

// pushEvent 投递下行帧，队列满时丢弃最旧的一条，避免阻塞读协程
func (p *Pile) pushEvent(f ykc.Frame) {
	select {
	case p.events <- f:
	default:
		select {
		case <-p.events:
		default:
		}
		select {
		case p.events <- f:
		default:
		}
	}
}

// login 发送登录认证并等待应答
func (p *Pile) login(ctx context.Context) bool {
	body := p.spec.BuildLogin(ykc.LoginInfo{
		PileNo:     p.cfg.PileNo,
		PileType:   byte(p.cfg.PileType),
		GunCount:   byte(len(p.guns)),
		ProgramVer: p.cfg.ProgramVer,
		NetType:    1,
		Sim:        "89860123456789012345",
		Supplier:   4,
		Token:      p.cfg.PileNo,
		Phone:      "13800138000",
		Secret:     "",
	})
	if err := p.send(ykc.CmdLogin, body, "登录认证"); err != nil {
		p.setState(StatusError, err.Error())
		return false
	}

	deadline := time.Now().Add(loginTimeout)
	for {
		wait := time.Until(deadline)
		if wait <= 0 {
			p.setState(StatusError, "登录应答超时")
			p.log.Errorf("桩 %s 登录应答超时", p.cfg.PileNo)
			return false
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case f := <-p.events:
			timer.Stop()
			if f.Cmd == ykc.CmdLoginAck {
				ack := ykc.ParseLoginAck(f.Body)
				if ack.Result == 0x00 {
					p.mu.Lock()
					p.loggedIn = true
					p.mu.Unlock()
					p.log.Infof("桩 %s 平台时间: %s", p.cfg.PileNo, ack.Time.Format("2006-01-02 15:04:05"))
					return true
				}
				p.setState(StatusError, "平台拒绝登录")
				p.log.Errorf("桩 %s 登录被拒绝(结果码 0x%02X)", p.cfg.PileNo, ack.Result)
				return false
			}
			// 登录前的其它下行帧直接处理
			p.handleDown(f)
		case <-timer.C:
			p.setState(StatusError, "登录应答超时")
			p.log.Errorf("桩 %s 登录应答超时", p.cfg.PileNo)
			return false
		}
	}
}

// serveLoop 业务主循环：定时上送 + 下行帧处理 + 外部指令
func (p *Pile) serveLoop(ctx context.Context, appCfg store.AppConfig) {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	p.requestBillingModel()
	last := time.Now()

	for {
		select {
		case <-ctx.Done():
			return
		case f := <-p.events:
			p.handleDown(f)
		case c := <-p.cmds:
			p.handleCommand(c)
		case now := <-ticker.C:
			dt := now.Sub(last).Seconds()
			last = now
			p.onTick(now, dt, appCfg)
		}
	}
}

// onTick 周期任务：推进充电模拟、上送心跳与实时数据、补发交易记录
func (p *Pile) onTick(now time.Time, dt float64, appCfg store.AppConfig) {
	p.mu.Lock()
	billing := p.billing
	guns := p.guns
	p.mu.Unlock()

	price := 0.0
	seg := 0
	if billing != nil {
		price = billing.PriceAt(now)
		seg = billing.SegmentAt(now)
	}

	heartbeat := time.Duration(appCfg.HeartbeatSec) * time.Second
	if heartbeat <= 0 {
		heartbeat = 10 * time.Second
	}
	idlePeriod := time.Duration(appCfg.RealTimeIdleSec) * time.Second
	if idlePeriod <= 0 {
		idlePeriod = 300 * time.Second
	}
	chargePeriod := time.Duration(appCfg.RealTimeChargeSec) * time.Second
	if chargePeriod <= 0 {
		chargePeriod = 15 * time.Second
	}

	for _, g := range guns {
		// 心跳：每枪独立周期，错开 200ms 避免同帧突发
		if now.Sub(g.lastHeartbeat) >= heartbeat {
			g.lastHeartbeat = now.Add(time.Duration(g.no) * 200 * time.Millisecond)
			p.sendHeartbeat(g)
		}

		// 充电过程推进
		if g.session != nil && g.session.Phase == PhaseCharging {
			g.session.Advance(dt, price, seg, p.cfg.RatedPower)
			if done, reason := g.session.CheckTarget(); done {
				p.finishCharge(g, reason)
				continue
			}

			// 启动序列：握手 → 参数配置 →（V2.1）充电机启动完成 / VIN 上报，各只发送一次
			if !g.session.Handshaked {
				g.session.Handshaked = true
				p.sendHandshake(g)
				p.sendParamConfig(g)
			}
			if !g.session.MotorStarted && p.spec.Code == ykc.V21 {
				g.session.MotorStarted = true
				p.sendMotorStart(g)
			}
			if !g.session.VinUploaded && g.session.StartType == ykc.StartTypeVin && p.spec.Code == ykc.V21 {
				g.session.VinUploaded = true
				p.sendVinUpload(g)
			}

			// BMS 过程帧：0x23 / 0x25 按 15s 周期上送
			if now.Sub(g.lastBms) >= bmsPeriod {
				g.lastBms = now
				p.sendBmsQa(g)
				p.sendBmsStatus(g)
			}
		}

		// 实时数据：充电中按短周期，空闲按长周期，状态变位立即上送
		period := idlePeriod
		charging := g.session != nil && g.session.Phase == PhaseCharging
		if charging {
			period = chargePeriod
		}
		if g.dirty || now.Sub(g.lastRealTime) >= period {
			g.lastRealTime = now
			g.dirty = false
			p.sendRealTime(g)
		}

		// 启动确认超时
		if g.session != nil && g.session.Phase == PhaseWaitAck && now.After(g.session.WaitUntil) {
			p.log.Errorf("桩 %s 枪 %d 启动确认超时，取消本次充电", p.cfg.PileNo, g.no)
			p.mu.Lock()
			g.session = nil
			g.status = GunPlugged
			p.mu.Unlock()
			p.notify()
		}

		// 交易记录补发（未收到平台确认）
		if g.session != nil && g.session.Phase == PhaseStopping &&
			now.After(g.session.TradeSentAt.Add(tradeRetryAfter)) {
			if g.session.TradeRetry >= tradeMaxRetry {
				p.log.Warnf("桩 %s 枪 %d 交易记录确认超时已达上限，结束本次会话", p.cfg.PileNo, g.no)
				p.mu.Lock()
				g.session = nil
				g.status = GunPlugged
				p.mu.Unlock()
				p.notify()
				continue
			}
			p.sendTrade(g)
		}
	}

	// 存在进行中的会话时周期性刷新界面（管理器内部有节流）
	for _, g := range guns {
		if g.session != nil {
			p.notify()
			break
		}
	}
}

// ---------------- 上行报文 ----------------

func (p *Pile) send(cmd byte, body []byte, desc string) error {
	if p.conn == nil {
		return fmt.Errorf("连接未建立")
	}
	p.seq++
	raw := p.spec.Encode(p.seq, cmd, body, time.Now())
	// 写超时保证退出时不会因为对端不读而卡住连接销毁
	_ = p.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := p.conn.Write(raw); err != nil {
		p.log.Errorf("桩 %s 发送 0x%02X(%s) 失败: %v", p.cfg.PileNo, cmd, desc, err)
		return err
	}
	p.sentFrames++
	msg := desc
	if detail := p.spec.DescribeFrame(cmd, body); detail != "" {
		msg = desc + " | " + detail
	}
	p.log.Frame(logger.LevelInfo, p.cfg.PileNo, 0, "TX", fmt.Sprintf("0x%02X %s", cmd, desc), msg, ykc.ToHex(raw))
	return nil
}

func (p *Pile) sendHeartbeat(g *gun) {
	status := byte(0x00)
	p.mu.Lock()
	if g.status == GunFault {
		status = 0x01
	}
	p.mu.Unlock()
	body := ykc.BuildHeartbeat(p.cfg.PileNo, g.no, status)
	_ = p.send(ykc.CmdHeartbeat, body, fmt.Sprintf("心跳 枪%d", g.no))
}

// requestBillingModel 登录后请求计费模型
func (p *Pile) requestBillingModel() {
	body := ykc.BuildBillingVerify(p.cfg.PileNo, 0x0100)
	_ = p.send(ykc.CmdBillingVerify, body, "计费模型验证请求")
}

func (p *Pile) sendBillingRequest() {
	body := p.spec.BuildBillingRequest(p.cfg.PileNo, 0x0100)
	_ = p.send(ykc.CmdBillingModel, body, "计费模型请求")
}

// sendRealTime 上送实时监测数据
func (p *Pile) sendRealTime(g *gun) {
	p.mu.Lock()
	s := g.session
	status := byte(ykc.GunStatusIdle)
	switch g.status {
	case GunFault:
		status = ykc.GunStatusFault
	case GunCharging:
		status = ykc.GunStatusCharging
	}
	if !p.loggedIn {
		status = ykc.GunStatusOffline
	}
	plugged := byte(0x00)
	if g.plugged || s != nil {
		plugged = 0x01
	}
	data := ykc.RealTimeData{
		TradeNo:        "",
		PileNo:         p.cfg.PileNo,
		GunNo:          g.no,
		Status:         status,
		GunHome:        ykc.GunHomeUnkown,
		Plugged:        plugged,
		GunTemp:        0,
		BatteryMaxTemp: 0,
		Soc:            0,
		RemainMinutes:  0,
	}
	if s != nil {
		data.TradeNo = s.TradeNo
		data.Voltage = s.Voltage
		data.Current = s.Current
		data.GunTemp = s.GunTemp
		data.BatteryMaxTemp = s.BatteryTemp
		data.Soc = int(s.Soc)
		data.ChargeMinutes = s.Minutes()
		data.RemainMinutes = s.RemainMinutes()
		data.Energy = s.Energy
		data.LossEnergy = s.LossEnergy
		data.Amount = s.Amount
		data.MeterValue = s.MeterEnd
		data.PileTemp = 30
		data.Smoke = 0x02
	}
	p.mu.Unlock()

	body := p.spec.BuildRealTimeData(data)
	_ = p.send(ykc.CmdRealTimeData, body, fmt.Sprintf("实时数据 枪%d", g.no))
}

// ---------------- 充电过程 BMS 报文 ----------------

// sendHandshake 上送 0x15 充电握手（车辆电池 / BMS 参数）
func (p *Pile) sendHandshake(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	h := ykc.Handshake{BmsInfo: s.BMS, TradeNo: s.TradeNo, PileNo: p.cfg.PileNo, GunNo: g.no}
	p.mu.Unlock()
	_ = p.send(ykc.CmdHandshake, ykc.BuildHandshake(h), fmt.Sprintf("充电握手 枪%d", g.no))
}

// sendParamConfig 上送 0x17 参数配置
func (p *Pile) sendParamConfig(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	cfg := ykc.ParamConfig{
		TradeNo:        s.TradeNo,
		PileNo:         p.cfg.PileNo,
		GunNo:          g.no,
		CellMaxVoltage: 4.2,
		MaxCurrent:     s.MaxCurrent,
		TotalEnergy:    s.BatteryKwh,
		MaxVoltage:     s.MaxVoltage,
		MaxTemp:        55,
		Soc:            s.Soc,
		Voltage:        s.Voltage,
		PileMaxVoltage: s.MaxVoltage,
		PileMinVoltage: s.MinVoltage,
		PileMaxCurrent: s.MaxCurrent,
		PileMinCurrent: 0,
	}
	p.mu.Unlock()
	_ = p.send(ykc.CmdParamConfig, ykc.BuildParamConfig(cfg), fmt.Sprintf("参数配置 枪%d", g.no))
}

// sendMotorStart 上送 0x4F 充电机启动完成（V2.1）
func (p *Pile) sendMotorStart(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	m := ykc.MotorStart{
		BmsInfo:     s.BMS,
		TradeNo:     s.TradeNo,
		PileNo:      p.cfg.PileNo,
		GunNo:       g.no,
		StartResult: 0x00,
		MeterValue:  s.MeterEnd,
	}
	p.mu.Unlock()
	_ = p.send(ykc.CmdMotorStart, ykc.BuildMotorStart(m), fmt.Sprintf("充电机启动完成 枪%d", g.no))
}

// sendVinUpload 上送 0xA9 VIN 码（V2.1）
func (p *Pile) sendVinUpload(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	vin := s.Vin
	p.mu.Unlock()
	if vin == "" {
		return
	}
	_ = p.send(ykc.CmdVinUpload, ykc.BuildVinUpload(p.cfg.PileNo, g.no, vin, time.Now()), fmt.Sprintf("VIN 上报 枪%d", g.no))
}

// sendBmsQa 上送 0x23 充电过程 BMS 需求 & 充电机输出
func (p *Pile) sendBmsQa(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	q := ykc.BmsQa{
		TradeNo:        s.TradeNo,
		PileNo:         p.cfg.PileNo,
		GunNo:          g.no,
		VoltageDemand:  s.Voltage,
		CurrentDemand:  s.Current,
		ChargeMode:     s.chargeMode(),
		VoltageMeas:    s.Voltage,
		CurrentMeas:    s.Current,
		MaxCellVoltage: uint16(s.cellVoltage() * 100),
		MaxCellGroup:   0,
		Soc:            byte(s.Soc),
		RemainMinutes:  uint16(s.RemainMinutes()),
		VoltageOutput:  s.Voltage,
		CurrentOutput:  s.Current,
		ChargeMinutes:  uint16(s.Minutes()),
	}
	p.mu.Unlock()
	_ = p.send(ykc.CmdBmsQa, ykc.BuildBmsQa(q), fmt.Sprintf("BMS需求与充电机输出 枪%d", g.no))
}

// sendBmsStatus 上送 0x25 充电过程 BMS 信息
func (p *Pile) sendBmsStatus(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	st := ykc.BmsStatus{
		TradeNo:   s.TradeNo,
		PileNo:    p.cfg.PileNo,
		GunNo:     g.no,
		MaxCellNo: 1,
		MaxTemp:   s.BatteryTemp,
		MaxTempNo: 1,
		MinTemp:   s.BatteryTemp - 3,
		MinTempNo: 1,
	}
	p.mu.Unlock()
	_ = p.send(ykc.CmdBmsStatus, ykc.BuildBmsStatus(st), fmt.Sprintf("BMS信息 枪%d", g.no))
}

// sendChargeFinish 上送 0x19 充电结束
func (p *Pile) sendChargeFinish(g *gun) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	cell := s.cellVoltage()
	f := ykc.ChargeFinish{
		TradeNo:       s.TradeNo,
		PileNo:        p.cfg.PileNo,
		GunNo:         g.no,
		Soc:           byte(s.Soc),
		MinCellVol:    cell - 0.1,
		MaxCellVol:    cell + 0.05,
		MinTemp:       s.BatteryTemp - 4,
		MaxTemp:       s.BatteryTemp,
		ChargeMinutes: uint16(s.Minutes()),
		Energy:        s.Energy,
		MotorNo:       "MC01",
	}
	p.mu.Unlock()
	_ = p.send(ykc.CmdChargeFinish, ykc.BuildChargeFinish(f), fmt.Sprintf("充电结束 枪%d", g.no))
}

// sendStopAborts 上送充电阶段 BMS 中止（0x1D）与充电阶段充电机中止（0x21）
func (p *Pile) sendStopAborts(g *gun, bmsReason, motorReason byte) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	tradeNo := s.TradeNo
	p.mu.Unlock()
	_ = p.send(ykc.CmdBmsStop, ykc.BuildBmsStop(tradeNo, p.cfg.PileNo, g.no, bmsReason, 0x0000, 0x00),
		fmt.Sprintf("充电阶段BMS中止 枪%d", g.no))
	_ = p.send(ykc.CmdMotorStop, ykc.BuildMotorStop(tradeNo, p.cfg.PileNo, g.no, motorReason, 0x0000, 0x00),
		fmt.Sprintf("充电阶段充电机中止 枪%d", g.no))
}

// startCharge 发起启动充电申请
func (p *Pile) startCharge(g *gun, req StartRequest) {
	p.mu.Lock()
	if g.session != nil {
		p.mu.Unlock()
		p.log.Warnf("桩 %s 枪 %d 正在充电，忽略本次启动", p.cfg.PileNo, g.no)
		return
	}
	if p.status != StatusOnline {
		p.mu.Unlock()
		p.log.Warnf("桩 %s 未在线，无法启动充电", p.cfg.PileNo)
		return
	}
	g.plugged = true
	g.status = GunStarting
	p.mu.Unlock()

	tradeNo := p.nextTradeNo(g.no)
	target := req.Target
	battery := req.BatteryKwh
	if battery <= 0 {
		battery = 60
	}
	startSoc := req.StartSoc
	if startSoc <= 0 {
		startSoc = 20
	}
	p.mu.Lock()
	if req.MaxVoltage > 0 {
		g.maxVoltage = req.MaxVoltage
	}
	if req.MaxCurrent > 0 {
		g.maxCurrent = req.MaxCurrent
	}
	s := NewSession(tradeNo, req.StartType, req.CardNo, req.Vin, target,
		battery, startSoc, g.maxVoltage, g.maxCurrent, p.meterBase())
	g.session = s
	g.dirty = true
	p.mu.Unlock()

	body := ykc.BuildApplyCharge(ykc.ApplyCharge{
		PileNo:    p.cfg.PileNo,
		GunNo:     g.no,
		StartType: req.StartType,
		NeedPwd:   0,
		CardNo:    req.CardNo,
		Vin:       req.Vin,
	})
	// 0x31 / 0xA5 申请启动充电不带交易流水号，平台在确认帧中生成并回传后覆盖本地流水号
	_ = p.send(p.spec.ApplyCmd, body, fmt.Sprintf("申请启动充电 枪%d", g.no))
	p.log.Infof("桩 %s 枪 %d 发起启动(%s)，目标 %s", p.cfg.PileNo, g.no,
		startTypeDesc(req.StartType), targetDesc(target))
	p.notify()
}

// finishCharge 结束充电并上送交易记录
func (p *Pile) finishCharge(g *gun, reason byte) {
	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	s.EndTime = time.Now()
	s.StopReason = reason
	s.Phase = PhaseStopping
	g.status = GunStopping
	g.lastResult = s
	g.dirty = true
	p.mu.Unlock()

	p.log.Infof("桩 %s 枪 %d 结束充电：%s，累计 %.4f kWh / %.2f 元 / %d 分钟 / SOC %d%%",
		p.cfg.PileNo, g.no, ykc.StopReasonDesc(reason), s.Energy, s.Amount, s.Minutes(), int(s.Soc))
	p.notify()
	p.sendChargeFinish(g) // 0x19 充电结束
	p.sendRealTime(g)
	p.sendTrade(g)
}

// sendDeviceError 上送设备故障（V2.1 为 0x50，V1.x 退化为 0x1B 错误报文）
func (p *Pile) sendDeviceError(g *gun) {
	if p.spec.Code == ykc.V21 {
		d := ykc.DeviceError{PileNo: p.cfg.PileNo, GunNo: g.no, ErrorType: 0x04, ErrorCode: 0x0001, Time: time.Now()}
		_ = p.send(ykc.CmdDeviceError, ykc.BuildDeviceError(d), fmt.Sprintf("设备故障上送 枪%d", g.no))
		return
	}
	tradeNo := ""
	p.mu.Lock()
	if g.session != nil {
		tradeNo = g.session.TradeNo
	}
	p.mu.Unlock()
	_ = p.send(ykc.CmdError, ykc.BuildError(tradeNo, p.cfg.PileNo, g.no, [8]byte{0x01}), fmt.Sprintf("错误报文 枪%d", g.no))
}

// sendDeviceErrorReset 上送设备故障复位（V2.1 0x4B）
func (p *Pile) sendDeviceErrorReset(g *gun) {
	if p.spec.Code != ykc.V21 {
		return
	}
	d := ykc.DeviceError{PileNo: p.cfg.PileNo, GunNo: g.no, ErrorType: 0x04, ErrorCode: 0x0001, Time: time.Now()}
	_ = p.send(ykc.CmdDeviceErrorReset, ykc.BuildDeviceError(d), fmt.Sprintf("设备故障复位上送 枪%d", g.no))
}

// sendTrade 上送交易记录
func (p *Pile) sendTrade(g *gun) {
	p.mu.Lock()
	s := g.session
	billing := p.billing
	p.mu.Unlock()
	if s == nil {
		return
	}
	s.TradeRetry++
	s.TradeSentAt = time.Now()

	tradeType := ykc.TradeTypeCard
	switch s.StartType {
	case ykc.StartTypeVin:
		tradeType = ykc.TradeTypeVin
	case ykc.StartTypeRemote, ykc.StartTypeAccount:
		tradeType = ykc.TradeTypeApp
	}
	rec := ykc.TradeRecord{
		TradeNo:     s.TradeNo,
		PileNo:      p.cfg.PileNo,
		GunNo:       g.no,
		StartTime:   s.StartTime,
		EndTime:     s.EndTime,
		MeterNo:     "20260501",
		Rates:       s.BuildRates(billing),
		MeterStart:  s.MeterStart,
		MeterEnd:    s.MeterEnd,
		TotalEnergy: s.Energy,
		LossEnergy:  s.LossEnergy,
		Amount:      s.Amount,
		Vin:         s.Vin,
		TradeType:   tradeType,
		TradeTime:   time.Now(),
		StopReason:  s.StopReason,
		HalfHourKwh: s.HalfHour,
	}
	body := p.spec.BuildTrade(rec)
	cmd := p.spec.TradeCmdFor(len(rec.Rates))
	_ = p.send(cmd, body, fmt.Sprintf("交易记录 枪%d 流水号 %s", g.no, s.TradeNo))
	p.notify()
}

// ---------------- 下行报文处理 ----------------

func (p *Pile) handleDown(f ykc.Frame) {
	desc := ykc.CmdDesc(f.Cmd)
	// 打印服务端下发的原始帧字节（含序列号/长度/CRC），与 TX 上行 hex 对称，便于按字节核对序号回显。
	rxMsg := desc
	if detail := p.spec.DescribeFrame(f.Cmd, f.Body); detail != "" {
		rxMsg = desc + " | " + detail
	}
	p.log.Frame(logger.LevelInfo, p.cfg.PileNo, 0, "RX", fmt.Sprintf("0x%02X %s seq=%d", f.Cmd, desc, f.Seq), rxMsg, ykc.ToHex(f.Raw))

	switch f.Cmd {
	case ykc.CmdLoginAck:
		ack := ykc.ParseLoginAck(f.Body)
		p.log.Infof("桩 %s 登录应答：结果 0x%02X", p.cfg.PileNo, ack.Result)
	case ykc.CmdHeartbeatAck:
		// 心跳应答无需处理
	case ykc.CmdBillingVerifyAck:
		modelNo, result := ykc.ParseBillingVerifyAck(f.Body)
		p.log.Infof("桩 %s 计费模型验证应答：编号 0x%04X 结果 %d", p.cfg.PileNo, modelNo, result)
		if result != 0x00 {
			p.sendBillingRequest()
		}
	case ykc.CmdBillingModelAck, ykc.CmdBillingModelAckDV:
		model := p.spec.ParseBillingModel(f.Body)
		p.mu.Lock()
		p.billing = model
		p.mu.Unlock()
		p.log.Infof("桩 %s 计费模型：%s", p.cfg.PileNo, model.Describe())
		p.notify()
	case ykc.CmdBillingSetting, ykc.CmdBillingSettingDV:
		model := p.spec.ParseBillingModel(f.Body)
		p.mu.Lock()
		p.billing = model
		p.mu.Unlock()
		_ = p.send(ykc.CmdBillingSettingAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "计费模型设置应答")
		p.log.Infof("桩 %s 收到计费模型设置：%s", p.cfg.PileNo, model.Describe())
		p.notify()
	case ykc.CmdTimeSync:
		pileNo, t := ykc.ParseTimeSync(f.Body)
		_ = p.send(ykc.CmdTimeSyncAck, ykc.BuildTimeSyncAck(pileNo, time.Now()), "对时设置应答")
		p.log.Infof("桩 %s 对时设置：平台时间 %s", p.cfg.PileNo, t.Format("2006-01-02 15:04:05"))
	case ykc.CmdReadRealTime:
		pileNo, gunNo := ykc.ParseReadRealTime(f.Body)
		p.log.Infof("桩 %s 平台召唤实时数据 枪%d", pileNo, gunNo)
		if g := p.gunByNo(gunNo); g != nil {
			p.sendRealTime(g)
		}
	case ykc.CmdApplyChargeAck, ykc.CmdApplyCharge2Ack:
		p.handleApplyChargeAck(f)
	case ykc.CmdRemoteCharge, ykc.CmdRemoteCharge2:
		p.handleRemoteCharge(f)
	case ykc.CmdRemoteStop:
		p.handleRemoteStop(f)
	case ykc.CmdTradeAck:
		p.handleTradeAck(f)
	case ykc.CmdBalanceUpdate:
		_ = p.send(ykc.CmdBalanceUpdateAck, append(append(ykc.BcdEncode(p.cfg.PileNo, 7), make([]byte, 8)...), 0x00), "余额更新应答")
	case ykc.CmdCardSync:
		_ = p.send(ykc.CmdCardSyncAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00, 0x00), "卡数据同步应答")
	case ykc.CmdCardClear:
		_ = p.send(ykc.CmdCardClearAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00, 0x00), "卡数据清除应答")
	case ykc.CmdCardQuery:
		_ = p.send(ykc.CmdCardQueryAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "卡数据查询应答")
	case ykc.CmdParamSetting:
		if len(f.Body) >= 8 {
			_ = p.send(ykc.CmdParamSettingAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), f.Body[7], 0x00), "工作参数设置应答")
		}
	case ykc.CmdMaxPower:
		if len(f.Body) >= 8 {
			_ = p.send(ykc.CmdMaxPowerAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), f.Body[7], 0x00), "最大功率下发应答")
		}
	case ykc.CmdRemoteRestart:
		_ = p.send(ykc.CmdRemoteRestartAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "远程重启应答")
	case ykc.CmdRemoteUpdate:
		_ = p.send(ykc.CmdRemoteUpdateAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "远程更新应答")
	case ykc.CmdKeyUpdate:
		_ = p.send(ykc.CmdKeyUpdateAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "密钥更新应答")
	case ykc.CmdLog:
		body := append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00, 0x00, 0x00, 0x00, 0x00, 0x00)
		_ = p.send(ykc.CmdLogAck, body, "日志召唤应答")
	case ykc.CmdTradeLog:
		if len(f.Body) >= 24 {
			body := append(ykc.BcdEncode(ykc.BcdDecode(f.Body[:16]), 16),
				append(ykc.BcdEncode(p.cfg.PileNo, 7), f.Body[23], 0x01, 0x00)...)
			_ = p.send(ykc.CmdTradeLogAck, body, "交易记录召唤确认")
		}
	case ykc.CmdRemoteLock:
		_ = p.send(ykc.CmdRemoteLockAck, append(append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), make([]byte, 4)...), "遥控地锁应答")
	case ykc.CmdQrPrefix:
		p.handleQrPrefix(f)
	case ykc.CmdQrSetting:
		_ = p.send(ykc.CmdQrSettingAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00, 0x00), "二维码设置应答")
	case ykc.CmdPlatformConnect:
		_ = p.send(ykc.CmdPlatformConnectAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "平台连接设置应答")
	case ykc.CmdParamSetting2:
		_ = p.send(ykc.CmdParamSetting2Ack, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00, 0x00), "参数设置应答")
	case ykc.CmdMotorStartAck, ykc.CmdDeviceErrorAck, ykc.CmdDeviceErrorResetAck, ykc.CmdVinUploadAck:
		// 平台确认类帧，无需应答
	case ykc.CmdQrSend:
		p.handleQrSend(f)
	case ykc.CmdQrSend2:
		p.handleQrSend2(f)
	case ykc.CmdRemoteParallel:
		// 并充启机暂不支持，回失败应答 0xA3
		p.handleRemoteParallel(f)
	default:
		p.log.Warnf("桩 %s 收到未处理下行帧 0x%02X", p.cfg.PileNo, f.Cmd)
	}
}

// handleQrPrefix 处理 0xF0 二维码前缀下发：解析前缀并保存，按协议回 0xF1 应答。
func (p *Pile) handleQrPrefix(f ykc.Frame) {
	prefix, format := ykc.ParseQrPrefix(f.Body)
	if prefix == "" {
		p.log.Warnf("桩 %s 二维码前缀为空，忽略", p.cfg.PileNo)
		_ = p.send(ykc.CmdQrPrefixAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x01), "二维码前缀应答")
		return
	}
	p.mu.Lock()
	p.qrPrefix = prefix
	p.qrFormat = format
	p.mu.Unlock()
	_ = p.send(ykc.CmdQrPrefixAck, append(ykc.BcdEncode(p.cfg.PileNo, 7), 0x00), "二维码前缀应答")
	p.log.Infof("桩 %s 收到二维码前缀（格式 %d）：%s", p.cfg.PileNo, format, prefix)
	p.notify()
}

// handleQrSend 处理 0x9C 平台下发二维码（V1.6 补充，带枪号），保存该枪二维码并回 0x9B 应答。
func (p *Pile) handleQrSend(f ykc.Frame) {
	gunNo, url := ykc.ParseQrSend(f.Body)
	if url == "" {
		_ = p.send(ykc.CmdQrSendAck, ykc.BuildQrSendAck(p.cfg.PileNo, gunNo, 0x00), "桩应答平台下发二维码")
		p.log.Warnf("桩 %s 平台下发二维码 枪%d 内容为空，忽略", p.cfg.PileNo, gunNo)
		return
	}
	p.setGunQrCode(gunNo, url)
	_ = p.send(ykc.CmdQrSendAck, ykc.BuildQrSendAck(p.cfg.PileNo, gunNo, 0x01), "桩应答平台下发二维码")
	p.log.Infof("桩 %s 收到平台下发二维码 枪%d：%s", p.cfg.PileNo, gunNo, url)
	p.notify()
}

// handleQrSend2 处理 0x9E 平台下发二维码（V1.6 补充，带桩编号+枪号），保存该枪二维码并回 0x9B 应答。
func (p *Pile) handleQrSend2(f ykc.Frame) {
	pileNo, gunNo, url := ykc.ParseQrSend2(f.Body)
	if url == "" {
		_ = p.send(ykc.CmdQrSendAck, ykc.BuildQrSendAck(p.cfg.PileNo, gunNo, 0x00), "桩应答平台下发二维码")
		p.log.Warnf("桩 %s 平台下发二维码(带桩编号 %s) 枪%d 内容为空，忽略", p.cfg.PileNo, pileNo, gunNo)
		return
	}
	p.setGunQrCode(gunNo, url)
	_ = p.send(ykc.CmdQrSendAck, ykc.BuildQrSendAck(p.cfg.PileNo, gunNo, 0x01), "桩应答平台下发二维码")
	p.log.Infof("桩 %s 收到平台下发二维码(带桩编号 %s) 枪%d：%s", p.cfg.PileNo, pileNo, gunNo, url)
	p.notify()
}

// setGunQrCode 保存指定枪的二维码内容（0x9C/0x9E 按枪下发）
func (p *Pile) setGunQrCode(gunNo byte, url string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, g := range p.guns {
		if g.no == gunNo {
			g.qrCode = url
			return
		}
	}
	p.log.Warnf("桩 %s 平台下发二维码枪号非法: %d", p.cfg.PileNo, gunNo)
}

// clearQrLocked 清空二维码前缀与各枪二维码（断线后不保存，调用方需持有 p.mu）
func (p *Pile) clearQrLocked() {
	p.qrPrefix = ""
	p.qrFormat = 0
	for _, g := range p.guns {
		g.qrCode = ""
	}
}

// handleApplyChargeAck 平台确认启动充电
func (p *Pile) handleApplyChargeAck(f ykc.Frame) {
	ack := ykc.ParseApplyChargeAck(f.Body)
	g := p.gunByNo(ack.GunNo)
	if g == nil {
		p.log.Warnf("桩 %s 启动确认枪号非法: %d", p.cfg.PileNo, ack.GunNo)
		return
	}
	p.log.Infof("桩 %s 枪 %d 启动确认：流水号 %s 余额 %.2f 元 鉴权标志 0x%02X 失败原因 %d",
		p.cfg.PileNo, g.no, ack.TradeNo, ack.Balance, ack.AuthFlag, ack.FailReason)

	p.mu.Lock()
	s := g.session
	if s == nil {
		p.mu.Unlock()
		return
	}
	// 鉴权成功标志 0x01 成功 / 0x00 失败；失败原因 0x00 表示无失败
	if ack.AuthFlag != 0x01 || ack.FailReason != 0x00 {
		p.mu.Unlock()
		p.log.Errorf("桩 %s 枪 %d 启动失败，鉴权标志 0x%02X 失败原因 %d", p.cfg.PileNo, g.no, ack.AuthFlag, ack.FailReason)
		p.mu.Lock()
		g.session = nil
		g.status = GunPlugged
		p.mu.Unlock()
		p.notify()
		return
	}
	s.Phase = PhaseCharging
	s.Balance = ack.Balance
	if meaningfulTradeNo(ack.TradeNo) {
		// 平台在确认帧中生成的权威交易流水号（服务端当前为占位，可能回传全 0），
		// 仅当回传值有效时才覆盖本地流水号，后续实时数据 / 交易记录统一使用
		s.TradeNo = ack.TradeNo
	}
	g.status = GunCharging
	g.dirty = true
	p.mu.Unlock()

	p.log.Infof("桩 %s 枪 %d 开始充电，流水号 %s", p.cfg.PileNo, g.no, s.TradeNo)
	p.sendRealTime(g)
	p.notify()
}

// handleRemoteCharge 平台远程启机
func (p *Pile) handleRemoteCharge(f ykc.Frame) {
	if !ykc.ValidRemoteChargeBody(f.Cmd, f.Body) {
		p.log.Errorf("桩 %s 收到非法远程启机数据帧 0x%02X（%dB），交易流水号须为 16 字节 BCD 且报文长度符合协议，不响应",
			p.cfg.PileNo, f.Cmd, len(f.Body))
		return
	}
	rc := ykc.ParseRemoteCharge(f.Body)
	p.log.Infof("桩 %s 收到远程启机：流水号 %s 桩编号 %s 枪号 %d", p.cfg.PileNo, rc.TradeNo, rc.PileNo, rc.GunNo)
	if strings.TrimLeft(rc.PileNo, "0") != strings.TrimLeft(p.cfg.PileNo, "0") {
		_ = p.send(p.spec.RemoteStartAck, ykc.BuildRemoteStartAck(rc.TradeNo, p.cfg.PileNo, rc.GunNo, 0x00, 0x01), "远程启机回复")
		p.log.Warnf("桩 %s 拒绝远程启机：设备编号不匹配 %s", p.cfg.PileNo, rc.PileNo)
		return
	}
	g := p.gunByNo(rc.GunNo)
	if g == nil {
		_ = p.send(p.spec.RemoteStartAck, ykc.BuildRemoteStartAck(rc.TradeNo, p.cfg.PileNo, rc.GunNo, 0x00, 0x01), "远程启机回复")
		return
	}
	p.mu.Lock()
	if g.session != nil {
		p.mu.Unlock()
		_ = p.send(p.spec.RemoteStartAck, ykc.BuildRemoteStartAck(rc.TradeNo, p.cfg.PileNo, rc.GunNo, 0x00, 0x02), "远程启机回复")
		p.log.Warnf("桩 %s 枪 %d 已在充电，拒绝远程启机", p.cfg.PileNo, g.no)
		return
	}
	g.plugged = true
	g.status = GunCharging
	// 平台远程启机不带充电目标，仅按平台停机指令或 SOC 充满结束
	target := ChargeTarget{}
	cardNo := strings.TrimLeft(rc.CardNo, "0")
	s := NewSession(rc.TradeNo, ykc.StartTypeRemote, cardNo, "", target,
		60, 20, g.maxVoltage, g.maxCurrent, p.meterBase())
	s.Phase = PhaseCharging
	s.Balance = rc.Balance
	g.session = s
	g.dirty = true
	p.mu.Unlock()

	_ = p.send(p.spec.RemoteStartAck, ykc.BuildRemoteStartAck(rc.TradeNo, p.cfg.PileNo, rc.GunNo, 0x01, 0x00), "远程启机回复")
	p.log.Infof("桩 %s 枪 %d 远程启机成功，流水号 %s", p.cfg.PileNo, g.no, rc.TradeNo)
	p.sendRealTime(g)
	p.notify()
}

// handleRemoteStop 平台远程停机
func (p *Pile) handleRemoteStop(f ykc.Frame) {
	pileNo, gunNo := ykc.ParseRemoteStop(f.Body)
	g := p.gunByNo(gunNo)
	if g == nil {
		_ = p.send(ykc.CmdRemoteStopAck, ykc.BuildRemoteStopAck(pileNo, gunNo, 0x00, 0x01), "远程停机回复")
		return
	}
	p.mu.Lock()
	s := g.session
	p.mu.Unlock()
	if s == nil {
		_ = p.send(ykc.CmdRemoteStopAck, ykc.BuildRemoteStopAck(pileNo, gunNo, 0x00, 0x02), "远程停机回复")
		p.log.Warnf("桩 %s 枪 %d 未处于充电状态，忽略远程停机", p.cfg.PileNo, gunNo)
		return
	}
	_ = p.send(ykc.CmdRemoteStopAck, ykc.BuildRemoteStopAck(pileNo, gunNo, 0x01, 0x00), "远程停机回复")
	p.finishCharge(g, ykc.StopReasonRemote)
}

// handleRemoteParallel 平台远程并充启机（0xA4），当前不支持并充，回失败应答 0xA3
func (p *Pile) handleRemoteParallel(f ykc.Frame) {
	tradeNo := ""
	if len(f.Body) >= 16 {
		tradeNo = ykc.BcdDecode(f.Body[:16])
	}
	gunNo := byte(0x01)
	if len(f.Body) >= 24 {
		gunNo = f.Body[23]
	}
	_ = p.send(ykc.CmdRemoteParallelAck, ykc.BuildRemoteParallelAck(tradeNo, p.cfg.PileNo, gunNo, 0x00, 0x03, 0x00, ""), "远程并充启机回复")
	p.log.Warnf("桩 %s 枪 %d 收到远程并充启机，当前不支持并充，回失败应答", p.cfg.PileNo, gunNo)
}

// handleTradeAck 平台确认交易记录
func (p *Pile) handleTradeAck(f ykc.Frame) {
	tradeNo, result := ykc.ParseTradeAck(f.Body)
	p.log.Infof("桩 %s 交易记录确认：流水号 %s 结果 %d", p.cfg.PileNo, tradeNo, result)

	p.mu.Lock()
	var hit *gun
	for _, g := range p.guns {
		if g.session != nil && sameTradeNo(g.session.TradeNo, tradeNo) {
			hit = g
			break
		}
	}
	if hit != nil {
		hit.session.Phase = PhaseSettled
		hit.session = nil
		if hit.plugged {
			hit.status = GunPlugged
		} else {
			hit.status = GunIdle
		}
		hit.dirty = true
	} else {
		p.log.Warnf("桩 %s 交易记录确认流水号未匹配到会话：%s", p.cfg.PileNo, tradeNo)
	}
	p.mu.Unlock()
	p.notify()
}

// sameTradeNo 比较交易流水号时忽略前导 0，兼容平台 16B BCD 右对齐补 0 回传（如 28 位原值回传为 32 位）。
func sameTradeNo(a, b string) bool {
	return strings.TrimLeft(a, "0") == strings.TrimLeft(b, "0")
}

// ---------------- 外部指令 ----------------

func (p *Pile) handleCommand(c command) {
	switch c.kind {
	case cmdStart:
		if g := p.gunByNo(byte(c.req.GunNo)); g != nil {
			p.startCharge(g, c.req)
		}
	case cmdStop:
		if g := p.gunByNo(byte(c.gun)); g != nil {
			p.mu.Lock()
			s := g.session
			p.mu.Unlock()
			if s != nil {
				// 手动停止：先上送 BMS 主动中止、充电机人工中止，再上送充电结束与交易记录
				p.sendStopAborts(g, ykc.BmsStopReasonChargerActive, ykc.MotorStopReasonManual)
				p.finishCharge(g, ykc.StopReasonManual)
			} else {
				p.log.Warnf("桩 %s 枪 %d 未在充电，忽略停止指令", p.cfg.PileNo, g.no)
			}
		}
	case cmdPlug:
		if g := p.gunByNo(byte(c.gun)); g != nil {
			p.mu.Lock()
			g.plugged = true
			if g.status == GunIdle {
				g.status = GunPlugged
			}
			g.dirty = true
			p.mu.Unlock()
			p.notify()
		}
	case cmdUnplug:
		if g := p.gunByNo(byte(c.gun)); g != nil {
			p.mu.Lock()
			g.plugged = false
			if g.session == nil {
				g.status = GunIdle
			}
			g.dirty = true
			p.mu.Unlock()
			p.notify()
		}
	case cmdFault:
		if g := p.gunByNo(byte(c.gun)); g != nil {
			p.mu.Lock()
			charging := g.session != nil && g.session.Phase == PhaseCharging
			p.mu.Unlock()
			p.sendDeviceError(g)
			if charging {
				// 充电中注入故障：中止充电并上送充电结束 / 交易记录
				p.finishCharge(g, ykc.StopReasonFault)
			}
			p.mu.Lock()
			g.status = GunFault
			g.dirty = true
			p.mu.Unlock()
			p.notify()
		}
	case cmdClearFault:
		if g := p.gunByNo(byte(c.gun)); g != nil {
			p.mu.Lock()
			g.status = GunIdle
			g.dirty = true
			p.mu.Unlock()
			p.sendDeviceErrorReset(g)
			p.notify()
		}
	}
}

// ---------------- 内部工具 ----------------

func (p *Pile) gunByNo(no byte) *gun {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, g := range p.guns {
		if g.no == no {
			return g
		}
	}
	return nil
}

// meaningfulTradeNo 判断平台回传的流水号是否有效（非空且非全 0）。
// 服务端当前 0x32 / 0xA6 确认为占位实现，可能回传 16 字节全 0 的流水号。
func meaningfulTradeNo(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return true
		}
	}
	return false
}

// nextTradeNo 生成交易流水号：桩号(14) + 枪号(2) + 时间(12) + 序号(4) = 32 位 BCD
func (p *Pile) nextTradeNo(gunNo byte) string {
	p.mu.Lock()
	p.seq++
	n := p.seq
	p.mu.Unlock()
	now := time.Now()
	return fmt.Sprintf("%s%02d%02d%02d%02d%02d%02d%02d%04d",
		p.cfg.PileNo, gunNo,
		now.Year()%100, now.Month(), now.Day(), now.Hour(), now.Minute(), now.Second(),
		n%10000)
}

// meterBase 电表起值基准（按桩号派生，保证同一枪每次充电递增）
func (p *Pile) meterBase() float64 {
	return 1000 + float64(time.Now().Unix()%100000)/10
}

func (p *Pile) setState(status string, err string) {
	p.mu.Lock()
	p.status = status
	p.lastError = err
	p.mu.Unlock()
	p.notify()
}

// ---------------- 状态快照 ----------------

// Snapshot 生成前端展示用的桩状态快照
func (p *Pile) Snapshot() PileView {
	p.mu.Lock()
	defer p.mu.Unlock()

	v := PileView{
		ID:          p.cfg.ID,
		PileNo:      p.cfg.PileNo,
		Version:     string(p.spec.Code),
		VersionDesc: p.spec.Desc,
		Addr:        p.Addr(),
		Status:      p.status,
		GunCount:    len(p.guns),
		PileType:    pileTypeDesc(p.cfg.PileType),
		RatedPower:  p.cfg.RatedPower,
		ProgramVer:  p.cfg.ProgramVer,
		Enabled:     p.cfg.Enabled,
		LoggedIn:    p.loggedIn,
		LastError:   p.lastError,
		SentFrames:  p.sentFrames,
		RecvFrames:  p.recvFrames,
		QrPrefix:    p.qrPrefix,
		Guns:        make([]GunView, 0, len(p.guns)),
	}
	if p.connectedAt != nil {
		v.ConnectedAt = p.connectedAt.Format("2006-01-02 15:04:05")
	}
	if p.billing != nil {
		v.Billing = p.billing.Describe()
		v.BillingModel = BuildBillingView(p.billing, time.Now())
	}
	for _, g := range p.guns {
		gv := g.view()
		if gv.QrCode == "" && p.qrPrefix != "" {
			// 0xF0 仅下发前缀，桩侧按格式补 14 位桩编号（0x00）或桩编号+2 位枪编号（0x01）
			qr := p.qrPrefix
			if !strings.Contains(qr, p.cfg.PileNo) {
				qr += p.cfg.PileNo
			}
			if p.qrFormat == 0x01 {
				qr += fmt.Sprintf("%02d", g.no)
			}
			gv.QrCode = qr
		}
		v.Guns = append(v.Guns, gv)
	}
	return v
}

// view 枪状态快照
func (g *gun) view() GunView {
	v := GunView{
		No:       int(g.no),
		Status:   g.status,
		Plugged:  g.plugged,
		MaxVolts: g.maxVoltage,
		MaxAmps:  g.maxCurrent,
		QrCode:   g.qrCode,
	}
	switch g.status {
	case GunFault:
		v.StatusCode = ykc.GunStatusFault
	case GunCharging:
		v.StatusCode = ykc.GunStatusCharging
	default:
		v.StatusCode = ykc.GunStatusIdle
	}
	s := g.session
	if s == nil {
		// 会话已释放时展示最近一次充电的结算数据
		s = g.lastResult
	}
	if s == nil {
		return v
	}
	v.TradeNo = s.TradeNo
	v.Voltage = round2(s.Voltage)
	v.Current = round2(s.Current)
	v.Power = round2(s.Power)
	v.Soc = int(s.Soc)
	v.Energy = round4(s.Energy)
	v.Amount = round2(s.Amount)
	v.Minutes = s.Minutes()
	v.RemainMinutes = s.RemainMinutes()
	v.GunTemp = s.GunTemp
	v.BatteryTemp = s.BatteryTemp
	v.Balance = s.Balance
	v.Progress = s.Progress()
	v.Target = s.Target
	v.StartType = startTypeDesc(s.StartType)
	v.CardNo = s.CardNo
	v.Vin = s.Vin
	if s.Phase == PhaseStopping || s.Phase == PhaseSettled {
		v.StopReason = ykc.StopReasonDesc(s.StopReason)
	}
	if s.Phase == PhaseWaitAck {
		wait := time.Until(s.WaitUntil).Seconds()
		if wait > 0 {
			v.WaitSeconds = int(wait)
		}
	}
	return v
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func round4(f float64) float64 { return math.Round(f*10000) / 10000 }

func pileTypeDesc(t int) string {
	if t == 1 {
		return "交流"
	}
	return "直流"
}

func startTypeDesc(t byte) string {
	switch t {
	case ykc.StartTypeCard:
		return "刷卡"
	case ykc.StartTypeAccount:
		return "账号"
	case ykc.StartTypeVin:
		return "VIN"
	case ykc.StartTypeRemote:
		return "平台远程"
	}
	return "刷卡"
}

func targetDesc(t ChargeTarget) string {
	switch t.Mode {
	case TargetAmount:
		return fmt.Sprintf("金额 %.2f 元", t.Amount)
	case TargetTime:
		return fmt.Sprintf("时长 %.0f 分钟", t.Minute)
	case TargetEnergy:
		return fmt.Sprintf("电量 %.2f kWh", t.Energy)
	case TargetSoc:
		return fmt.Sprintf("SOC %d%%", t.Soc)
	}
	return "-"
}
