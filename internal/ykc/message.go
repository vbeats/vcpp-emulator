package ykc

import (
	"strconv"
	"strings"
	"time"
)

// ---------------- 业务枚举 ----------------

// 枪状态（0x13 实时监测）
const (
	GunStatusOffline  byte = 0x00 // 离线
	GunStatusFault    byte = 0x01 // 故障
	GunStatusIdle     byte = 0x02 // 空闲
	GunStatusCharging byte = 0x03 // 充电
)

// 枪归位状态
const (
	GunHomeNo     byte = 0x00
	GunHomeYes    byte = 0x01
	GunHomeUnkown byte = 0x02
)

// 启动方式
const (
	StartTypeCard    byte = 0x01 // 刷卡
	StartTypeAccount byte = 0x02 // 账号
	StartTypeVin     byte = 0x03 // VIN 码
	StartTypeRemote  byte = 0x04 // 平台远程启机（本地展示用，不属于 0x31 启动方式枚举）
)

// 交易标识
const (
	TradeTypeApp     byte = 0x01 // app 启动
	TradeTypeCard    byte = 0x02 // 卡启动
	TradeTypeOffline byte = 0x04 // 离线卡启动
	TradeTypeVin     byte = 0x05 // VIN 启动
)

// 停止原因
const (
	StopReasonRemote   byte = 0x40 // APP 远程停止
	StopReasonSocFull  byte = 0x41 // SOC 100%
	StopReasonEnergy   byte = 0x42 // 电量满足
	StopReasonAmount   byte = 0x43 // 金额满足
	StopReasonTime     byte = 0x44 // 时间满足
	StopReasonManual   byte = 0x45 // 手动停止
	StopReasonCardStop byte = 0x46 // 刷卡停止
	StopReasonFault    byte = 0x6A // 系统闭锁（异常中止）
	StopReasonUnknown  byte = 0x90 // 未知原因
)

// BMS 中止充电原因（0x1D 第 4 字节）：7-8 位为充电机主动中止，01 表示主动中止
const BmsStopReasonChargerActive byte = 0x40

// 充电机中止充电原因（0x21 第 4 字节）：3-4 位为人工中止，01 表示人工中止
const MotorStopReasonManual byte = 0x04

// StopReasonDesc 停止原因描述
func StopReasonDesc(r byte) string {
	switch r {
	case StopReasonRemote:
		return "APP 远程停止"
	case StopReasonSocFull:
		return "SOC 达到 100%"
	case StopReasonEnergy:
		return "充电电量满足设定条件"
	case StopReasonAmount:
		return "充电金额满足设定条件"
	case StopReasonTime:
		return "充电时间满足设定条件"
	case StopReasonManual:
		return "手动停止充电"
	case StopReasonCardStop:
		return "刷卡停止充电"
	case StopReasonFault:
		return "系统闭锁"
	default:
		return "未知原因停止"
	}
}

// 费率段名称
var sectionNames = []string{"尖", "峰", "平", "谷", "深谷"}

// SectionName 费率段名称
func SectionName(i int) string {
	if i >= 0 && i < len(sectionNames) {
		return sectionNames[i]
	}
	return "段"
}

// ---------------- 计费模型 ----------------

// Section 费率段（电费率 + 服务费率，单位 元/度）
type Section struct {
	Ep float64 `json:"ep"` // 电费率
	Sp float64 `json:"sp"` // 服务费率
}

// Price 合计单价
func (s Section) Price() float64 { return s.Ep + s.Sp }

// BillingModel 计费模型（0x0A / 0x58）
type BillingModel struct {
	ModelNo   uint16    `json:"modelNo"`   // 计费模型编号
	Sections  []Section `json:"sections"`  // 费率段
	LossRatio byte      `json:"lossRatio"` // 计损比例
	RateIndex []byte    `json:"rateIndex"` // 48 个半小时时段各自指向的费率段
}

// PriceAt 取指定时刻的单价（元/度）
func (m *BillingModel) PriceAt(t time.Time) float64 {
	if m == nil || len(m.Sections) == 0 {
		return 0
	}
	idx := t.Hour()*2 + t.Minute()/30
	if idx < 0 || idx > 47 {
		idx = 0
	}
	seg := 0
	if len(m.RateIndex) == 48 {
		seg = int(m.RateIndex[idx])
	}
	if seg < 0 || seg >= len(m.Sections) {
		seg = 0
	}
	return m.Sections[seg].Price()
}

// SegmentAt 取指定时刻的费率段索引
func (m *BillingModel) SegmentAt(t time.Time) int {
	if m == nil || len(m.Sections) == 0 {
		return 0
	}
	idx := t.Hour()*2 + t.Minute()/30
	if idx < 0 || idx > 47 {
		idx = 0
	}
	if len(m.RateIndex) == 48 {
		return int(m.RateIndex[idx])
	}
	return 0
}

// Describe 计费模型描述
func (m *BillingModel) Describe() string {
	if m == nil || len(m.Sections) == 0 {
		return "-"
	}
	var sb strings.Builder
	for i, s := range m.Sections {
		sb.WriteString(SectionName(i))
		sb.WriteString(":")
		sb.WriteString(formatFloat(s.Price(), 5))
		sb.WriteString(" ")
	}
	return strings.TrimSpace(sb.String())
}

func formatFloat(f float64, prec int) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(f, 'f', prec, 64), "0"), ".")
}

// ---------------- 上行报文构造 ----------------

// LoginInfo 登录参数
type LoginInfo struct {
	PileNo     string // 桩号（14 位数字）
	PileType   byte   // 0 直流 1 交流
	GunCount   byte   // 枪数量
	ProgramVer string // 程序版本（≤8 字符）
	NetType    byte   // 0 SIM 1 LAN 2 WAN 3 其他
	Sim        string // SIM 卡号（≤20 位数字）
	Supplier   byte   // 0 移动 2 电信 3 联通 4 其他
	Token      string // Token（V1.8+，≤14 位数字）
	Phone      string // 手机号码（V2.1）
	Secret     string // 随机密钥密文（V1.8+，88 字节）
}

// BuildLogin 构造 0x01 登录认证消息体
func (v *Spec) BuildLogin(info LoginInfo) []byte {
	ver := v.ProtocolVersionBytes()
	body := make([]byte, 0, 148)
	if v.LoginKind >= 1 {
		secret := make([]byte, 88)
		copy(secret, info.Secret)
		body = append(body, secret...)
	}
	body = append(body, BcdEncode(info.PileNo, 7)...)
	body = append(body, info.PileType, info.GunCount)
	body = append(body, ver...)
	prog := make([]byte, 8)
	copy(prog, info.ProgramVer)
	body = append(body, prog...)
	body = append(body, info.NetType)
	body = append(body, BcdEncode(info.Sim, 10)...)
	body = append(body, info.Supplier)
	if v.LoginKind >= 1 {
		body = append(body, BcdEncode(info.Token, 7)...)
	}
	if v.LoginKind >= 2 {
		phone := make([]byte, 11)
		copy(phone, info.Phone)
		body = append(body, phone...)
		body = append(body, 0x03, 0x03) // 支持网络制式 / 当前网络制式
		body = append(body, lonBytes(116.397, 39.909)...)
	}
	return body
}

// lonBytes 经纬度（4B，偏移 +180 / +90，6 位小数）
func lonBytes(lon, lat float64) []byte {
	lonWire := uint32((lon + 180) * 1_000_000)
	latWire := uint32((lat + 90) * 1_000_000)
	b := make([]byte, 8)
	b[0] = byte(lonWire >> 24)
	b[1] = byte(lonWire >> 16)
	b[2] = byte(lonWire >> 8)
	b[3] = byte(lonWire)
	b[4] = byte(latWire >> 24)
	b[5] = byte(latWire >> 16)
	b[6] = byte(latWire >> 8)
	b[7] = byte(latWire)
	return b
}

// BuildHeartbeat 构造 0x03 心跳消息体：桩编号 7B + 枪号 1B + 枪状态 1B
func BuildHeartbeat(pileNo string, gunNo byte, status byte) []byte {
	body := make([]byte, 0, 9)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, status)
	return body
}

// BuildBillingVerify 构造 0x05 计费模型验证请求：桩编号 7B + 模型编号 2B
func BuildBillingVerify(pileNo string, modelNo uint16) []byte {
	body := make([]byte, 0, 9)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, byte(modelNo>>8), byte(modelNo))
	return body
}

// BuildBillingRequest 构造 0x09 计费模型请求（V2.1 携带计费模型编号）
func (v *Spec) BuildBillingRequest(pileNo string, modelNo uint16) []byte {
	body := make([]byte, 0, 9)
	body = append(body, BcdEncode(pileNo, 7)...)
	if v.VariableRate {
		body = append(body, byte(modelNo>>8), byte(modelNo))
	}
	return body
}

// RealTimeData 0x13 上传实时监测数据
type RealTimeData struct {
	TradeNo        string
	PileNo         string
	GunNo          byte
	Status         byte
	GunHome        byte
	Plugged        byte
	Voltage        float64 // V
	Current        float64 // A
	GunTemp        int     // ℃
	GunLineCode    uint64
	Soc            int // %
	BatteryMaxTemp int // ℃
	ChargeMinutes  int
	RemainMinutes  int
	Energy         float64 // kWh
	LossEnergy     float64 // kWh（计损）
	Amount         float64 // 元
	Fault          uint16
	// V2.1 追加
	PileTemp   int
	Smoke      byte
	MeterValue float64
}

// BuildRealTimeData 构造 0x13 消息体（V1.x 60B / V2.1 67B）
func (v *Spec) BuildRealTimeData(d RealTimeData) []byte {
	body := make([]byte, 0, 67)
	body = append(body, BcdEncode(d.TradeNo, 16)...)
	body = append(body, BcdEncode(d.PileNo, 7)...)
	body = append(body, d.GunNo, d.Status, d.GunHome, d.Plugged)
	body = append(body, u16(ToWireVoltage(d.Voltage))...)
	body = append(body, u16(ToWireVoltage(d.Current))...)
	body = append(body, ToWireTemp(d.GunTemp))
	body = append(body, u64(d.GunLineCode)...)
	body = append(body, byte(d.Soc), ToWireTemp(d.BatteryMaxTemp))
	body = append(body, u16(uint16(d.ChargeMinutes))...)
	body = append(body, u16(uint16(d.RemainMinutes))...)
	body = append(body, u32(ToWireQuantity(d.Energy))...)
	body = append(body, u32(ToWireQuantity(d.LossEnergy))...)
	body = append(body, u32(ToWireQuantity(d.Amount))...)
	body = append(body, byte(d.Fault), byte(d.Fault>>8))
	if v.RealTimeExtra {
		body = append(body, ToWireTemp(d.PileTemp), d.Smoke)
		body = append(body, Uint64ToBin5(uint64(d.MeterValue*10000))...)
	}
	return body
}

// ApplyCharge 0x31 / 0xA5 申请启动充电
type ApplyCharge struct {
	PileNo    string
	GunNo     byte
	StartType byte   // 1 刷卡 2 账号 3 VIN
	NeedPwd   byte   // 0 不需要 1 需要
	CardNo    string // 账号或物理卡号（8B，不足补 0）
	Password  string // MD5 16 位小写
	Vin       string // VIN 码（反序上送）
}

// BuildApplyCharge 构造申请启动充电消息体（0x31 / 0xA5）。
//
// 文档 8.1：消息体 = 桩编号(7) + 枪号(1) + 启动方式(1) + 是否需要密码(1)
// + 账号或物理卡号(8) + 输入密码(16) + VIN 码(17)，共 51 字节，没有交易流水号；
// 交易流水号由平台在 0x32 / 0xA6 确认帧中生成并回传。
func BuildApplyCharge(a ApplyCharge) []byte {
	body := make([]byte, 0, 51)
	body = append(body, BcdEncode(a.PileNo, 7)...)
	body = append(body, a.GunNo, a.StartType, a.NeedPwd)
	card := make([]byte, 8)
	copy(card, a.CardNo)
	body = append(body, card...)
	pwd := make([]byte, 16)
	copy(pwd, a.Password)
	body = append(body, pwd...)
	vin := make([]byte, 17)
	if a.StartType == StartTypeVin && a.Vin != "" {
		// VIN 码在鉴权帧中反序上送
		r := []byte(a.Vin)
		for i := 0; i < len(r)/2; i++ {
			r[i], r[len(r)-1-i] = r[len(r)-1-i], r[i]
		}
		copy(vin, r)
	}
	body = append(body, vin...)
	return body
}

// BuildRemoteStartAck 构造 0x33 / 0xA7 远程启机命令回复
// 交易流水号 16B + 桩编号 7B + 枪号 1B + 启动结果 1B + 失败原因 1B
// 交易流水号统一按 32 位 BCD 右对齐（左侧补 0），与其他上行报文口径一致。
func BuildRemoteStartAck(tradeNo, pileNo string, gunNo, result, reason byte) []byte {
	body := make([]byte, 0, 26)
	body = append(body, BcdEncode(tradeNo, 16)...)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, result, reason)
	return body
}

// BuildRemoteStopAck 构造 0x35 远程停机命令回复
// 桩编号 7B + 枪号 1B + 停止结果 1B + 失败原因 1B
func BuildRemoteStopAck(pileNo string, gunNo, result, reason byte) []byte {
	body := make([]byte, 0, 10)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, result, reason)
	return body
}

// BuildRemoteParallelAck 构造 0xA3 并充启机回复
// 交易流水号 16B + 桩号 7B + 枪号 1B + 启动结果 1B + 失败原因 1B + 主辅枪标记 1B + 并充序号 6B
func BuildRemoteParallelAck(tradeNo, pileNo string, gunNo, result, reason, mainFlag byte, parallelSeq string) []byte {
	body := make([]byte, 0, 33)
	body = append(body, BcdEncode(tradeNo, 16)...)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, result, reason, mainFlag)
	body = append(body, BcdEncode(parallelSeq, 6)...)
	return body
}

// BuildTimeSyncAck 构造 0x55 对时设置应答：桩编号 7B + 时间 7B
func BuildTimeSyncAck(pileNo string, t time.Time) []byte {
	body := make([]byte, 0, 14)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, EncodeCP56(t)...)
	return body
}

// ---------------- 充电过程 BMS 报文构造 ----------------
//
// 以下帧与 GB/T 27930 充电握手 / 参数配置 / 充电过程 BMS 交互对应，
// 字段编码逐字节对齐服务端 vcpp 对应上行执行器的解析逻辑。

// ToWireCurrent 电流报文值：实际值 A -> 报文值（×0.1 后减 400 偏移）
func ToWireCurrent(a float64) uint16 {
	if a < 0 {
		a = 0
	}
	return uint16((a + 400) * 10)
}

// BmsInfo 车辆电池 / BMS 参数（充电握手、参数配置、充电机启动完成共用）
type BmsInfo struct {
	BmsVersion    [3]byte // BMS 通信协议版本
	BatteryType   byte    // 电池类型：0x03 磷酸铁锂 0x06 三元 0xFF 其他
	RatedCapacity float64 // 额定容量 Ah
	RatedVoltage  float64 // 额定总电压 V
	Manufacturer  string  // 电池生产厂商（≤4 ASCII）
	GroupNo       uint32  // 电池组序号
	ProduceYear   int     // 生产年份（编码时减 1985）
	ProduceMonth  byte    // 生产月
	ProduceDay    byte    // 生产日
	ChargeTimes   uint32  // 充电次数
	Ownership     byte    // 产权标识：0 租赁 1 车自有
	Vin           string  // VIN 码
	BmsSoftVer    string  // BMS 软件版本号（≤8）
}

// Handshake 0x15 充电握手
type Handshake struct {
	BmsInfo
	TradeNo string
	PileNo  string
	GunNo   byte
}

// BuildHandshake 构造 0x15 充电握手消息体（73 字节）
func BuildHandshake(h Handshake) []byte {
	body := make([]byte, 0, 73)
	body = append(body, BcdEncode(h.TradeNo, 16)...)
	body = append(body, BcdEncode(h.PileNo, 7)...)
	body = append(body, h.GunNo)
	body = append(body, h.BmsVersion[0], h.BmsVersion[1], h.BmsVersion[2])
	body = append(body, h.BatteryType)
	body = append(body, u16(ToWireVoltage(h.RatedCapacity))...)
	body = append(body, u16(ToWireVoltage(h.RatedVoltage))...)
	mfr := make([]byte, 4)
	copy(mfr, h.Manufacturer)
	body = append(body, mfr...)
	body = append(body, u32(h.GroupNo)...)
	body = append(body, byte(h.ProduceYear-1985), h.ProduceMonth, h.ProduceDay)
	body = append(body, u24(h.ChargeTimes)...)
	body = append(body, h.Ownership, 0x00)
	body = append(body, vinBytes(h.Vin, false)...)
	soft := make([]byte, 8)
	copy(soft, h.BmsSoftVer)
	body = append(body, soft...)
	return body
}

// ParamConfig 0x17 参数配置
type ParamConfig struct {
	TradeNo        string
	PileNo         string
	GunNo          byte
	CellMaxVoltage float64 // 单体最高允许充电电压 V（×0.01）
	MaxCurrent     float64 // 最高允许充电电流 A（×0.1 - 400）
	TotalEnergy    float64 // 标称总能量 kWh（×0.1）
	MaxVoltage     float64 // 最高允许充电总电压 V（×0.1）
	MaxTemp        int     // 最高允许温度 ℃（-50）
	Soc            float64 // SOC %（×0.1）
	Voltage        float64 // 当前电池电压 V（×0.1）
	PileMaxVoltage float64 // 桩最高输出电压 V（×0.1）
	PileMinVoltage float64 // 桩最低输出电压 V（×0.1）
	PileMaxCurrent float64 // 桩最大输出电流 A（×0.1 - 400）
	PileMinCurrent float64 // 桩最小输出电流 A（×0.1 - 400）
}

// BuildParamConfig 构造 0x17 参数配置消息体（45 字节）
func BuildParamConfig(p ParamConfig) []byte {
	body := make([]byte, 0, 45)
	body = append(body, BcdEncode(p.TradeNo, 16)...)
	body = append(body, BcdEncode(p.PileNo, 7)...)
	body = append(body, p.GunNo)
	body = append(body, u16(uint16(p.CellMaxVoltage*100))...)
	body = append(body, u16(ToWireCurrent(p.MaxCurrent))...)
	body = append(body, u16(ToWireVoltage(p.TotalEnergy))...)
	body = append(body, u16(ToWireVoltage(p.MaxVoltage))...)
	body = append(body, ToWireTemp(p.MaxTemp))
	body = append(body, u16(uint16(p.Soc*10))...)
	body = append(body, u16(ToWireVoltage(p.Voltage))...)
	body = append(body, u16(ToWireVoltage(p.PileMaxVoltage))...)
	body = append(body, u16(ToWireVoltage(p.PileMinVoltage))...)
	body = append(body, u16(ToWireCurrent(p.PileMaxCurrent))...)
	body = append(body, u16(ToWireCurrent(p.PileMinCurrent))...)
	return body
}

// BmsQa 0x23 充电过程 BMS 需求 & 充电机输出
type BmsQa struct {
	TradeNo        string
	PileNo         string
	GunNo          byte
	VoltageDemand  float64 // BMS 电压需求 V（×0.1）
	CurrentDemand  float64 // BMS 电流需求 A（×0.1 - 400）
	ChargeMode     byte    // 0x01 恒压 0x02 恒流
	VoltageMeas    float64 // BMS 充电电压测量值 V（×0.1）
	CurrentMeas    float64 // BMS 充电电流测量值 A（×0.1 - 400）
	MaxCellVoltage uint16  // 最高单体电压（低 12 位）
	MaxCellGroup   byte    // 最高单体电压所在组号（高 4 位）
	Soc            byte    // SOC %
	RemainMinutes  uint16  // 剩余充电时间 min
	VoltageOutput  float64 // 桩电压输出值 V（×0.1）
	CurrentOutput  float64 // 桩电流输出值 A（×0.1 - 400）
	ChargeMinutes  uint16  // 累计充电时间 min
}

// BuildBmsQa 构造 0x23 消息体（44 字节）
func BuildBmsQa(q BmsQa) []byte {
	body := make([]byte, 0, 44)
	body = append(body, BcdEncode(q.TradeNo, 16)...)
	body = append(body, BcdEncode(q.PileNo, 7)...)
	body = append(body, q.GunNo)
	body = append(body, u16(ToWireVoltage(q.VoltageDemand))...)
	body = append(body, u16(ToWireCurrent(q.CurrentDemand))...)
	body = append(body, q.ChargeMode)
	body = append(body, u16(ToWireVoltage(q.VoltageMeas))...)
	body = append(body, u16(ToWireCurrent(q.CurrentMeas))...)
	cell := uint16(q.MaxCellVoltage&0x0FFF) | uint16(q.MaxCellGroup&0x0F)<<12
	body = append(body, u16(cell)...)
	body = append(body, q.Soc)
	body = append(body, u16(q.RemainMinutes)...)
	body = append(body, u16(ToWireVoltage(q.VoltageOutput))...)
	body = append(body, u16(ToWireCurrent(q.CurrentOutput))...)
	body = append(body, u16(q.ChargeMinutes)...)
	return body
}

// BmsStatus 0x25 充电过程 BMS 信息
type BmsStatus struct {
	TradeNo     string
	PileNo      string
	GunNo       byte
	MaxCellNo   byte // 最高单体电压所在编号（1 起，编码减 1）
	MaxTemp     int  // 最高温度 ℃
	MaxTempNo   byte // 最高温度检测点编号（1 起，编码减 1）
	MinTemp     int  // 最低温度 ℃
	MinTempNo   byte // 最低温度检测点编号（1 起，编码减 1）
	StatusByte1 byte
	StatusByte2 byte
}

// BuildBmsStatus 构造 0x25 消息体（31 字节）
func BuildBmsStatus(s BmsStatus) []byte {
	body := make([]byte, 0, 31)
	body = append(body, BcdEncode(s.TradeNo, 16)...)
	body = append(body, BcdEncode(s.PileNo, 7)...)
	body = append(body, s.GunNo)
	body = append(body, s.MaxCellNo-1)
	body = append(body, ToWireTemp(s.MaxTemp))
	body = append(body, s.MaxTempNo-1)
	body = append(body, ToWireTemp(s.MinTemp))
	body = append(body, s.MinTempNo-1)
	body = append(body, s.StatusByte1, s.StatusByte2)
	return body
}

// ChargeFinish 0x19 充电结束
type ChargeFinish struct {
	TradeNo       string
	PileNo        string
	GunNo         byte
	Soc           byte    // 中止 SOC %
	MinCellVol    float64 // 单体最低电压 V（×0.01）
	MaxCellVol    float64 // 单体最高电压 V（×0.01）
	MinTemp       int     // 最低温度 ℃
	MaxTemp       int     // 最高温度 ℃
	ChargeMinutes uint16  // 累计充电时间 min
	Energy        float64 // 输出能量 kWh（×0.1）
	MotorNo       string  // 充电机编号（≤4）
}

// BuildChargeFinish 构造 0x19 消息体（39 字节）
func BuildChargeFinish(c ChargeFinish) []byte {
	body := make([]byte, 0, 39)
	body = append(body, BcdEncode(c.TradeNo, 16)...)
	body = append(body, BcdEncode(c.PileNo, 7)...)
	body = append(body, c.GunNo)
	body = append(body, c.Soc)
	body = append(body, u16(uint16(c.MinCellVol*100))...)
	body = append(body, u16(uint16(c.MaxCellVol*100))...)
	body = append(body, ToWireTemp(c.MinTemp))
	body = append(body, ToWireTemp(c.MaxTemp))
	body = append(body, u16(c.ChargeMinutes)...)
	body = append(body, u16(uint16(c.Energy*10))...)
	motor := make([]byte, 4)
	copy(motor, c.MotorNo)
	body = append(body, motor...)
	return body
}

// buildStopFrame 0x1D / 0x21 中止帧公共布局：交易流水号 + 桩号 + 枪号 + 中止原因 + 故障原因(2) + 错误原因
func buildStopFrame(tradeNo, pileNo string, gunNo, stopReason byte, faultReason uint16, errorReason byte) []byte {
	body := make([]byte, 0, 28)
	body = append(body, BcdEncode(tradeNo, 16)...)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, stopReason)
	body = append(body, u16(faultReason)...)
	body = append(body, errorReason)
	return body
}

// BuildBmsStop 构造 0x1D 充电阶段 BMS 中止
func BuildBmsStop(tradeNo, pileNo string, gunNo, stopReason byte, faultReason uint16, errorReason byte) []byte {
	return buildStopFrame(tradeNo, pileNo, gunNo, stopReason, faultReason, errorReason)
}

// BuildMotorStop 构造 0x21 充电阶段充电机中止
func BuildMotorStop(tradeNo, pileNo string, gunNo, stopReason byte, faultReason uint16, errorReason byte) []byte {
	return buildStopFrame(tradeNo, pileNo, gunNo, stopReason, faultReason, errorReason)
}

// BuildError 构造 0x1B 错误报文：交易流水号 + 桩号 + 枪号 + 8 字节错误位（全 0 表示正常）
func BuildError(tradeNo, pileNo string, gunNo byte, errorBits [8]byte) []byte {
	body := make([]byte, 0, 32)
	body = append(body, BcdEncode(tradeNo, 16)...)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo)
	body = append(body, errorBits[:]...)
	return body
}

// MotorStart 0x4F 充电机启动完成（V2.1）
type MotorStart struct {
	BmsInfo
	TradeNo     string
	PileNo      string
	GunNo       byte
	StartResult byte    // 启动结果 0x00 成功 0x01 失败
	FailReason  uint16  // 失败原因
	MeterValue  float64 // 当前电表总值 kWh（×0.0001，5B BIN）
}

// BuildMotorStart 构造 0x4F 充电机启动完成消息体（V2.1，83 字节）
func BuildMotorStart(m MotorStart) []byte {
	body := make([]byte, 0, 83)
	body = append(body, BcdEncode(m.TradeNo, 16)...)
	body = append(body, BcdEncode(m.PileNo, 7)...)
	body = append(body, m.GunNo)
	body = append(body, m.StartResult)
	body = append(body, u16(m.FailReason)...)
	body = append(body, Uint64ToBin5(uint64(m.MeterValue*10000))...)
	body = append(body, u16(ToWireVoltage(m.RatedVoltage))...)
	body = append(body, m.BmsVersion[0], m.BmsVersion[1], m.BmsVersion[2])
	body = append(body, m.BatteryType)
	body = append(body, u16(ToWireVoltage(m.RatedCapacity))...)
	body = append(body, u16(ToWireVoltage(m.RatedVoltage))...)
	mfr := make([]byte, 4)
	copy(mfr, m.Manufacturer)
	body = append(body, mfr...)
	body = append(body, u32(m.GroupNo)...)
	body = append(body, byte(m.ProduceYear-1985), m.ProduceMonth, m.ProduceDay)
	body = append(body, u24(m.ChargeTimes)...)
	body = append(body, m.Ownership, 0x00)
	body = append(body, vinBytes(m.Vin, false)...)
	soft := make([]byte, 8)
	copy(soft, m.BmsSoftVer)
	body = append(body, soft...)
	return body
}

// BuildVinUpload 构造 0xA9 充电桩上报 VIN 码：桩号(7) + 枪号(1) + VIN(17 反序) + 当前时间(7)
func BuildVinUpload(pileNo string, gunNo byte, vin string, t time.Time) []byte {
	body := make([]byte, 0, 32)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo)
	body = append(body, vinBytes(vin, true)...)
	body = append(body, EncodeCP56(t)...)
	return body
}

// DeviceError 0x50 设备故障上送 / 0x4B 设备故障复位上送
type DeviceError struct {
	PileNo    string
	GunNo     byte
	ErrorType byte // 0x01 车 0x02 车桩交互 0x03 桩/平台 0x04 桩 0x05 自定义
	ErrorCode uint16
	Time      time.Time
}

// BuildDeviceError 构造 0x50 / 0x4B 消息体：桩号(7) + 枪号(1) + 故障类型(1) + 故障编码(2) + 时间(7)
func BuildDeviceError(d DeviceError) []byte {
	body := make([]byte, 0, 18)
	body = append(body, BcdEncode(d.PileNo, 7)...)
	body = append(body, d.GunNo)
	body = append(body, d.ErrorType)
	body = append(body, u16(d.ErrorCode)...)
	body = append(body, EncodeCP56(d.Time)...)
	return body
}

// BuildLockUp 构造 0x61 地锁数据上送：桩号(7) + 枪号(1) + 车位锁状态(1) + 车位状态(1) + 地锁电量状态(1) + 报警状态(1) + 预留(4)
func BuildLockUp(pileNo string, gunNo, lockStatus, parkingStatus, powerStatus, alarmStatus byte) []byte {
	body := make([]byte, 0, 16)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, lockStatus, parkingStatus, powerStatus, alarmStatus)
	body = append(body, 0x00, 0x00, 0x00, 0x00)
	return body
}

// BuildQrSendAck 构造 0x9B 桩应答平台下发二维码：桩号(7) + 枪号(1) + 获取结果(1)
func BuildQrSendAck(pileNo string, gunNo, result byte) []byte {
	body := make([]byte, 0, 9)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, gunNo, result)
	return body
}

// RateAmount 单个费率段的电量与金额
type RateAmount struct {
	Price      float64 // 单价（电价 + 服务费）
	Energy     float64 // 电量
	LossEnergy float64 // 计损电量
	Amount     float64 // 金额
}

// TradeRecord 交易记录（0x3B / 0x3D）
type TradeRecord struct {
	TradeNo     string
	PileNo      string
	GunNo       byte
	StartTime   time.Time
	EndTime     time.Time
	MeterNo     string // 电表表号 6B BCD（V1.7+）
	Rates       []RateAmount
	MeterStart  float64
	MeterEnd    float64
	TotalEnergy float64
	LossEnergy  float64
	Amount      float64
	Vin         string
	TradeType   byte
	TradeTime   time.Time
	StopReason  byte
	CardNo      uint64
	// V2.1：48 个半小时时段电量
	HalfHourKwh []float64
}

// BuildTrade 构造交易记录消息体（按版本选择 0x3B / 0x3D / 0xB3 布局）
func (v *Spec) BuildTrade(r TradeRecord) []byte {
	if v.Code == V21 {
		return buildTradeV21(r)
	}
	if v.Code == V17 || v.Code == V18 {
		return buildTradeV17(r)
	}
	if len(r.Rates) > 4 {
		return buildTradeV15DeepValley(r)
	}
	return buildTradeV15(r)
}

// TradeCmdFor 根据费率段数返回交易记录帧类型（V1.5 / V1.6 深谷 5 段用 0xB3）
func (v *Spec) TradeCmdFor(rateCount int) byte {
	if (v.Code == V15 || v.Code == V16) && rateCount > 4 {
		return CmdTradeDeepValley
	}
	return v.TradeCmd
}

// buildTradeV15 0x3B（V1.5 / V1.6）：固定尖峰平谷 4 段，含电表起止值
func buildTradeV15(r TradeRecord) []byte {
	body := make([]byte, 0, 158)
	body = append(body, BcdEncode(r.TradeNo, 16)...)
	body = append(body, BcdEncode(r.PileNo, 7)...)
	body = append(body, r.GunNo)
	body = append(body, EncodeCP56(r.StartTime)...)
	body = append(body, EncodeCP56(r.EndTime)...)
	for i := 0; i < 4; i++ {
		body = append(body, rateBlock(r.Rates, i)...)
	}
	body = append(body, Uint64ToBin5(uint64(r.MeterStart*10000))...)
	body = append(body, Uint64ToBin5(uint64(r.MeterEnd*10000))...)
	body = append(body, u32(ToWireQuantity(r.TotalEnergy))...)
	body = append(body, u32(ToWireQuantity(r.LossEnergy))...)
	body = append(body, u32(ToWireQuantity(r.Amount))...)
	body = append(body, vinBytes(r.Vin, false)...)
	body = append(body, r.TradeType)
	body = append(body, EncodeCP56(r.TradeTime)...)
	body = append(body, r.StopReason)
	body = append(body, u64(r.CardNo)...)
	return body
}

// buildTradeV15DeepValley 0xB3（V1.5 / V1.6 深谷）：0x3B 基础上追加深谷段 16 字节，共 174 字节
func buildTradeV15DeepValley(r TradeRecord) []byte {
	body := make([]byte, 0, 174)
	body = append(body, BcdEncode(r.TradeNo, 16)...)
	body = append(body, BcdEncode(r.PileNo, 7)...)
	body = append(body, r.GunNo)
	body = append(body, EncodeCP56(r.StartTime)...)
	body = append(body, EncodeCP56(r.EndTime)...)
	for i := 0; i < 5; i++ {
		body = append(body, rateBlock(r.Rates, i)...)
	}
	body = append(body, Uint64ToBin5(uint64(r.MeterStart*10000))...)
	body = append(body, Uint64ToBin5(uint64(r.MeterEnd*10000))...)
	body = append(body, u32(ToWireQuantity(r.TotalEnergy))...)
	body = append(body, u32(ToWireQuantity(r.LossEnergy))...)
	body = append(body, u32(ToWireQuantity(r.Amount))...)
	body = append(body, vinBytes(r.Vin, false)...)
	body = append(body, r.TradeType)
	body = append(body, EncodeCP56(r.TradeTime)...)
	body = append(body, r.StopReason)
	body = append(body, u64(r.CardNo)...)
	return body
}

// buildTradeV17 0x3D（V1.7 / V1.8）：新增电表表号/密文/协议版本号/加密方式，深谷按长度识别
func buildTradeV17(r TradeRecord) []byte {
	body := make([]byte, 0, 217)
	body = append(body, BcdEncode(r.TradeNo, 16)...)
	body = append(body, BcdEncode(r.PileNo, 7)...)
	body = append(body, r.GunNo)
	body = append(body, EncodeCP56(r.StartTime)...)
	body = append(body, EncodeCP56(r.EndTime)...)
	body = append(body, BcdEncode(r.MeterNo, 6)...)
	body = append(body, make([]byte, 34)...) // 电表密文
	body = append(body, 0x01, 0x00)          // 电表协议版本号（小端）
	body = append(body, 0x00)                // 加密方式
	for i := 0; i < 4; i++ {
		body = append(body, rateBlock(r.Rates, i)...)
	}
	if len(r.Rates) > 4 {
		body = append(body, rateBlock(r.Rates, 4)...)
	}
	body = append(body, Uint64ToBin5(uint64(r.MeterStart*10000))...)
	body = append(body, Uint64ToBin5(uint64(r.MeterEnd*10000))...)
	body = append(body, u32(ToWireQuantity(r.TotalEnergy))...)
	body = append(body, u32(ToWireQuantity(r.LossEnergy))...)
	body = append(body, u32(ToWireQuantity(r.Amount))...)
	body = append(body, vinBytes(r.Vin, false)...)
	body = append(body, r.TradeType)
	body = append(body, EncodeCP56(r.TradeTime)...)
	body = append(body, r.StopReason)
	body = append(body, u64(r.CardNo)...)
	return body
}

// buildTradeV21 0x3D（V2.1）：费率时段数量 + N 段明细 + 48 个半小时时段电量
func buildTradeV21(r TradeRecord) []byte {
	body := make([]byte, 0, 394)
	body = append(body, BcdEncode(r.TradeNo, 16)...)
	body = append(body, BcdEncode(r.PileNo, 7)...)
	body = append(body, r.GunNo)
	body = append(body, EncodeCP56(r.StartTime)...)
	body = append(body, EncodeCP56(r.EndTime)...)
	body = append(body, BcdEncode(r.MeterNo, 6)...)
	body = append(body, make([]byte, 34)...)
	body = append(body, 0x01, 0x00)
	body = append(body, 0x00)
	body = append(body, Uint64ToBin5(uint64(r.MeterStart*10000))...)
	body = append(body, Uint64ToBin5(uint64(r.MeterEnd*10000))...)
	body = append(body, u32(ToWireQuantity(r.TotalEnergy))...)
	body = append(body, u32(ToWireQuantity(r.LossEnergy))...)
	body = append(body, u32(ToWireQuantity(r.Amount))...)
	body = append(body, vinBytes(r.Vin, false)...)
	body = append(body, r.TradeType)
	body = append(body, EncodeCP56(r.TradeTime)...)
	body = append(body, r.StopReason)
	body = append(body, u64(r.CardNo)...)
	body = append(body, byte(len(r.Rates)))
	for _, rate := range r.Rates {
		body = append(body, u32(ToWirePrice(rate.Price))...)
		body = append(body, u32(ToWireQuantity(rate.Energy))...)
		body = append(body, u32(ToWireQuantity(rate.LossEnergy))...)
		body = append(body, u32(ToWireQuantity(rate.Amount))...)
	}
	for i := 0; i < 48; i++ {
		var kwh float64
		if i < len(r.HalfHourKwh) {
			kwh = r.HalfHourKwh[i]
		}
		body = append(body, u32(ToWireQuantity(kwh))...)
	}
	return body
}

// rateBlock 单价 4B + 电量 4B + 计损电量 4B + 金额 4B
func rateBlock(rates []RateAmount, i int) []byte {
	out := make([]byte, 16)
	if i < len(rates) {
		copy(out[0:], u32(ToWirePrice(rates[i].Price)))
		copy(out[4:], u32(ToWireQuantity(rates[i].Energy)))
		copy(out[8:], u32(ToWireQuantity(rates[i].LossEnergy)))
		copy(out[12:], u32(ToWireQuantity(rates[i].Amount)))
	}
	return out
}

// vinBytes VIN 码 17B，无 VIN 时全 0xFF
func vinBytes(vin string, reverse bool) []byte {
	out := make([]byte, 17)
	if vin == "" {
		for i := range out {
			out[i] = 0xFF
		}
		return out
	}
	b := []byte(vin)
	if reverse {
		for i := 0; i < len(b)/2; i++ {
			b[i], b[len(b)-1-i] = b[len(b)-1-i], b[i]
		}
	}
	copy(out, b)
	return out
}

// ---------------- 下行报文解析 ----------------

// LoginAck 0x02 登录应答
type LoginAck struct {
	PileNo string
	Result byte // 0x00 成功 0x01 失败
	Time   time.Time
}

// ParseLoginAck 解析 0x02（桩编号 7B + 结果 1B + 系统时间 7B，尾部时间可能缺失）
func ParseLoginAck(body []byte) LoginAck {
	ack := LoginAck{Result: 0x01}
	if len(body) >= 7 {
		ack.PileNo = BcdDecode(body[:7])
	}
	if len(body) >= 8 {
		ack.Result = body[7]
	}
	if len(body) >= 15 {
		if t, err := DecodeCP56(body[8:15]); err == nil {
			ack.Time = t
		}
	}
	return ack
}

// ParseBillingVerifyAck 解析 0x06（桩编号 7B + 模型编号 2B + 验证结果 1B）
func ParseBillingVerifyAck(body []byte) (modelNo uint16, result byte) {
	if len(body) < 10 {
		return
	}
	modelNo = U16BE(body[7:9])
	result = body[9]
	return
}

// ParseBillingModel 解析 0x0A / 0x58 计费模型
func (v *Spec) ParseBillingModel(body []byte) *BillingModel {
	m := &BillingModel{}
	if len(body) < 9 {
		return m
	}
	m.ModelNo = U16BE(body[7:9])

	offset := 9
	count := v.RateSegment
	// V2.1 可变费率段：首字节为费率数量；服务端也可能在 V1.x 帧头下下发可变段计费模型
	// （帧体 = 桩号7 + 模型号2 + 费率数量1 + 8N + 计损1 + 48时段），按长度精确识别以免错位解析。
	variable := v.VariableRate
	if !variable && len(body) >= 10 {
		if n := int(body[offset]); n >= 1 && n <= 48 && len(body) == offset+1+8*n+1+48 {
			variable = true
		}
	}
	if variable {
		if len(body) <= offset {
			return m
		}
		count = int(body[offset])
		offset++
	} else {
		count = (len(body) - 58) / 8
	}
	if count < 0 {
		count = 0
	}
	if count > 48 {
		count = 48
	}
	for i := 0; i < count && offset+8 <= len(body); i++ {
		m.Sections = append(m.Sections, Section{
			Ep: WirePrice(U32LE(body[offset:])),
			Sp: WirePrice(U32LE(body[offset+4:])),
		})
		offset += 8
	}
	if offset < len(body) {
		m.LossRatio = body[offset]
		offset++
	}
	if offset+48 <= len(body) {
		m.RateIndex = append(m.RateIndex, body[offset:offset+48]...)
	}
	return m
}

// ApplyChargeAck 0x32 / 0xA6 确认启动充电
type ApplyChargeAck struct {
	TradeNo    string
	PileNo     string
	GunNo      byte
	CardNo     string  // 逻辑卡号 8B BCD
	Balance    float64 // 账户余额
	MaxPower   float64 // 最大功率 kW（V1.8+ 0xA6）
	AuthFlag   byte    // 鉴权成功标志
	FailReason byte
}

// ParseApplyChargeAck 解析 0x32 / 0xA6
func ParseApplyChargeAck(body []byte) ApplyChargeAck {
	ack := ApplyChargeAck{}
	if len(body) < 24 {
		return ack
	}
	ack.TradeNo = BcdDecode(body[:16])
	ack.PileNo = BcdDecode(body[16:23])
	ack.GunNo = body[23]
	if len(body) >= 32 {
		ack.CardNo = BcdDecode(body[24:32])
	}
	if len(body) >= 36 {
		ack.Balance = float64(U32LE(body[32:36])) / 100
	}
	switch {
	case len(body) >= 40:
		// V1.8+ 0xA6：余额之后携带 2B 最大功率，再跟鉴权标志与失败原因；V2.1 再追加 SOC 限制 + 电量限制
		ack.MaxPower = float64(U16LE(body[36:38]))
		ack.AuthFlag = body[38]
		ack.FailReason = body[39]
	case len(body) >= 38:
		// V1.5~V1.7 0x32：流水号 + 桩号 + 枪号 + 逻辑卡号(8) + 余额(4) + 鉴权标志 + 失败原因
		ack.AuthFlag = body[36]
		ack.FailReason = body[37]
	}
	return ack
}

// RemoteCharge 0x34 / 0xA8 远程控制启机
type RemoteCharge struct {
	TradeNo string
	PileNo  string
	GunNo   byte
	CardNo  string  // 逻辑卡号
	PhyCard uint64  // 物理卡号
	Balance float64 // 账户余额
}

// ParseRemoteCharge 解析 0x34 / 0xA8
// ValidRemoteChargeBody 校验 0x34 / 0xA8 远程启机报文是否合法：
// 交易流水号固定 16B BCD，桩编号 7B + 枪号 1B + 逻辑卡号 8B + 物理卡号 8B + 余额 4B = 44B；
// 0xA8（V1.8）另带最大功率 2B = 46B，V2.1 再带 SOC 限制 1B + 电量限制 4B = 51B。
func ValidRemoteChargeBody(cmd byte, body []byte) bool {
	switch cmd {
	case CmdRemoteCharge:
		return len(body) == 44 && isBcdBytes(body[:16])
	case CmdRemoteCharge2:
		return (len(body) == 46 || len(body) == 51) && isBcdBytes(body[:16])
	default:
		return false
	}
}

func isBcdBytes(b []byte) bool {
	for _, v := range b {
		if v>>4 > 9 || v&0x0F > 9 {
			return false
		}
	}
	return true
}

func ParseRemoteCharge(body []byte) RemoteCharge {
	rc := RemoteCharge{}
	if len(body) < 44 {
		return rc
	}
	rc.TradeNo = BcdDecode(body[:16])
	rc.PileNo = BcdDecode(body[16:23])
	rc.GunNo = body[23]
	if len(body) >= 32 {
		rc.CardNo = BcdDecode(body[24:32])
	}
	if len(body) >= 40 {
		rc.PhyCard = U64LE(body[32:40])
	}
	if len(body) >= 44 {
		rc.Balance = float64(U32LE(body[40:44])) / 100
	}
	return rc
}

// ParseRemoteStop 解析 0x36 远程停机（桩编号 7B + 枪号 1B）
func ParseRemoteStop(body []byte) (pileNo string, gunNo byte) {
	if len(body) < 8 {
		return
	}
	return BcdDecode(body[:7]), body[7]
}

// ParseTradeAck 解析 0x40 交易记录确认（流水号 16B + 结果 1B）
func ParseTradeAck(body []byte) (tradeNo string, result byte) {
	if len(body) < 17 {
		return
	}
	return BcdDecode(body[:16]), body[16]
}

// ParseTimeSync 解析 0x56 对时设置（桩编号 7B + 时间 7B）
func ParseTimeSync(body []byte) (pileNo string, t time.Time) {
	if len(body) < 7 {
		return
	}
	pileNo = BcdDecode(body[:7])
	if len(body) >= 14 {
		if v, err := DecodeCP56(body[7:14]); err == nil {
			t = v
		}
	}
	return
}

// ParseReadRealTime 解析 0x12 读取实时监测数据（桩编号 7B + 枪号 1B）
func ParseReadRealTime(body []byte) (pileNo string, gunNo byte) {
	if len(body) < 8 {
		return
	}
	return BcdDecode(body[:7]), body[7]
}

// ParseQrPrefix 解析 0xF0 二维码前缀下发。
// 消息体：桩编码(7B BCD) + 二维码格式(1B) + 前缀长度(1B) + 二维码前缀(ASCII 可变)。
// 二维码格式：0x00 前缀+桩编号；0x01 前缀+桩编号+枪编号。
// 返回前缀字符串与格式，长度越界时按实际可读字节截断。
func ParseQrPrefix(body []byte) (prefix string, format byte) {
	if len(body) < 9 {
		return
	}
	format = body[7]
	n := int(body[8])
	if n < 0 || n > len(body)-9 {
		n = len(body) - 9
	}
	if n > 0 {
		prefix = string(body[9 : 9+n])
	}
	return
}

// ParseQrSend 解析 0x9C 平台下发二维码（V1.6 补充）。
// 消息体：枪号(1B) + 二维码 URL 长度(2B 小端) + 二维码 URL(ASCII 可变)。
func ParseQrSend(body []byte) (gunNo byte, url string) {
	if len(body) < 3 {
		return
	}
	gunNo = body[0]
	n := int(U16LE(body[1:3]))
	if n < 0 || n > len(body)-3 {
		n = len(body) - 3
	}
	if n > 0 {
		url = string(body[3 : 3+n])
	}
	return
}

// ParseQrSend2 解析 0x9E 平台下发二维码（带桩编号，V1.6 补充）。
// 消息体：桩编号(7B BCD) + 枪号(1B) + 二维码 URL 长度(2B 小端) + 二维码 URL(ASCII 可变)。
func ParseQrSend2(body []byte) (pileNo string, gunNo byte, url string) {
	if len(body) < 10 {
		return
	}
	pileNo = BcdDecode(body[:7])
	gunNo = body[7]
	n := int(U16LE(body[8:10]))
	if n < 0 || n > len(body)-10 {
		n = len(body) - 10
	}
	if n > 0 {
		url = string(body[10 : 10+n])
	}
	return
}

// 小端写入辅助
func u16(v uint16) []byte {
	b := make([]byte, 2)
	PutU16LE(b, v)
	return b
}

// u24 写入 3 字节小端无符号数
func u24(v uint32) []byte {
	b := make([]byte, 3)
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	return b
}

func u32(v uint32) []byte {
	b := make([]byte, 4)
	PutU32LE(b, v)
	return b
}

func u64(v uint64) []byte {
	b := make([]byte, 8)
	PutU64LE(b, v)
	return b
}
