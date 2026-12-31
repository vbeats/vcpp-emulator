package emu

import (
	"testing"

	"vcpp-emulator/internal/logger"
	"vcpp-emulator/internal/store"
	"vcpp-emulator/internal/ykc"
)

// newTestManager 构造指向本机不可用端口的管理器，避免测试期间真实联网
func newTestManager(t *testing.T, autoConnect bool) (*Manager, *store.Store) {
	t.Helper()
	logBus, err := logger.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logBus.Close)

	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Default()
	cfg.Server = store.ServerConfig{Host: "127.0.0.1", Port: 1, Version: "V15"}
	cfg.AutoConnect = autoConnect
	cfg.Piles = []store.PileConfig{{
		ID: "pile-1", PileNo: "20260501000001", GunCount: 1,
		PileType: 0, RatedPower: 120, ProgramVer: "220422", Enabled: true,
	}}
	if err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(logBus, st, func() {})
	t.Cleanup(mgr.Shutdown)
	return mgr, st
}

// TestApplyKeepsOfflineByDefault 默认不自动连接：应用配置同步后桩保持未连接
func TestApplyKeepsOfflineByDefault(t *testing.T) {
	mgr, st := newTestManager(t, false)
	mgr.Apply(st.Get())

	p := mgr.get("pile-1")
	if p == nil {
		t.Fatal("桩未创建")
	}
	if p.IsRunning() || p.IsConnected() {
		t.Fatal("未开启自动连接时不应主动建立连接")
	}
	if got := mgr.Snapshot()[0].Status; got != StatusOffline {
		t.Fatalf("启动后桩状态应为 offline，实际 %s", got)
	}
}

// TestApplyAutoConnectsWhenEnabled 仅当显式开启 auto-connect 时才随配置同步自动连接
func TestApplyAutoConnectsWhenEnabled(t *testing.T) {
	mgr, st := newTestManager(t, true)
	mgr.Apply(st.Get())

	if !mgr.get("pile-1").IsRunning() {
		t.Fatal("开启自动连接后应进入连接流程")
	}
}

// TestManualStartStop 手动连接后停止，应彻底释放协程与连接
func TestManualStartStop(t *testing.T) {
	mgr, st := newTestManager(t, false)
	mgr.Apply(st.Get())

	if err := mgr.Start("pile-1"); err != nil {
		t.Fatal(err)
	}
	if !mgr.get("pile-1").IsRunning() {
		t.Fatal("手动启动后应进入连接流程")
	}
	if err := mgr.Stop("pile-1"); err != nil {
		t.Fatal(err)
	}
	if mgr.get("pile-1").IsRunning() {
		t.Fatal("停止后应释放运行协程")
	}
	if n := mgr.ConnectedCount(); n != 0 {
		t.Fatalf("停止后仍存在 %d 条连接", n)
	}
}

// TestHandleTradeAckIgnoresLeadingZeros 平台 0x40 回传的 32 位流水号带前导 0 时，仍应结算会话并退出「停止中」
func TestHandleTradeAckIgnoresLeadingZeros(t *testing.T) {
	logBus, err := logger.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logBus.Close)

	cfg := store.PileConfig{ID: "pile-1", PileNo: "37000100010001", GunCount: 1, Enabled: true}
	server := store.ServerConfig{Host: "127.0.0.1", Port: 1, Version: "V15"}
	p := NewPile(cfg, server, logBus, nil)
	g := p.guns[0]
	g.status = GunStopping
	g.plugged = true
	g.session = &Session{TradeNo: "0202612312138455487627137025", Phase: PhaseStopping}

	body := append(ykc.BcdEncode("00000202612312138455487627137025", 16), 0x00)
	p.handleTradeAck(ykc.Frame{Cmd: ykc.CmdTradeAck, Body: body})

	if g.status != GunPlugged || g.session != nil {
		t.Fatalf("收到交易记录确认后应结算为已插枪状态，实际 status=%s session=%v", g.status, g.session)
	}
	if !sameTradeNo("0202612312138455487627137025", "00000202612312138455487627137025") {
		t.Fatal("忽略前导 0 比较流水号应相等")
	}
}

// TestStopResetsGunState 断开连接（停止桩）时应复位全部枪状态：清空会话并回到空闲未插枪
func TestStopResetsGunState(t *testing.T) {
	logBus, err := logger.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logBus.Close)

	cfg := store.PileConfig{ID: "pile-1", PileNo: "37000100010001", GunCount: 2, Enabled: true}
	server := store.ServerConfig{Host: "127.0.0.1", Port: 1, Version: "V15"}
	p := NewPile(cfg, server, logBus, nil)
	p.guns[0].status = GunPlugged
	p.guns[0].plugged = true
	p.guns[1].status = GunStarting
	p.guns[1].plugged = true
	p.guns[1].session = &Session{TradeNo: "0202612312138455487627137025", Phase: PhaseWaitAck}
	p.guns[1].lastResult = &Session{TradeNo: "old"}
	p.qrPrefix = "https://qr.example/?No="
	p.guns[1].qrCode = "https://qr.example/1"

	p.Stop()

	for i, g := range p.guns {
		if g.status != GunIdle || g.plugged || g.session != nil || g.lastResult != nil || g.qrCode != "" {
			t.Fatalf("枪 %d 断开后未复位: status=%s plugged=%v session=%v lastResult=%v qr=%q",
				i+1, g.status, g.plugged, g.session, g.lastResult, g.qrCode)
		}
	}
	if p.qrPrefix != "" {
		t.Fatalf("断开后二维码前缀未清空: %q", p.qrPrefix)
	}
}
