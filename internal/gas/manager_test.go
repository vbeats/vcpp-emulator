package gas

import (
	"errors"
	"strings"
	"testing"

	"vcpp-emulator/internal/logger"
	"vcpp-emulator/internal/store"
)

// TestPushConnectionSwitch 数据推送默认未连接；连接后才外发，断开后停止外发；
// 本地订单历史不受连接状态影响。
func TestPushConnectionSwitch(t *testing.T) {
	logBus, err := logger.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer logBus.Close()

	cfg := store.Default()
	cfg.Gas = store.DefaultGas()
	var pushed []PushMessage
	m := NewManager(logBus, newTestStore(t, cfg), func() {}, func(msg PushMessage) {
		pushed = append(pushed, msg)
	})
	m.Apply(cfg)
	defer m.Shutdown()

	if m.PushConnected() {
		t.Fatal("启动后数据推送应处于未连接状态")
	}

	// 未连接时不外发推送消息，但订单历史照常记录
	if err := m.pusher.PushProgress(FuelProgress{DispenserNo: "01", NozzleNo: "1"}); !pushOK(err) {
		t.Fatal(err)
	}
	if err := m.pusher.PushOrder(FuelOrder{DispenserNo: "01", NozzleNo: "1"}); !pushOK(err) {
		t.Fatal(err)
	}
	if len(pushed) != 0 {
		t.Fatalf("未连接时不应外发推送消息: %d", len(pushed))
	}
	if len(m.Orders()) != 1 {
		t.Fatalf("订单历史应照常记录: %d", len(m.Orders()))
	}

	// 连接后正常外发
	if err := m.ConnectPush(); err != nil {
		t.Fatal(err)
	}
	if !m.PushConnected() {
		t.Fatal("连接后状态应为已连接")
	}
	if err := m.pusher.PushProgress(FuelProgress{DispenserNo: "01", NozzleNo: "1"}); !pushOK(err) {
		t.Fatal(err)
	}
	if len(pushed) != 1 || pushed[0].Kind != PushKindProgress {
		t.Fatalf("连接后应外发进度消息: %+v", pushed)
	}

	// 配置热更新不清除已建立的连接
	m.Apply(cfg)
	if !m.PushConnected() {
		t.Fatal("配置更新后应保持连接状态")
	}

	// 断开后不再外发
	m.DisconnectPush()
	if m.PushConnected() {
		t.Fatal("断开后状态应为未连接")
	}
	if err := m.pusher.PushProgress(FuelProgress{DispenserNo: "01", NozzleNo: "1"}); !pushOK(err) {
		t.Fatal(err)
	}
	if len(pushed) != 1 {
		t.Fatalf("断开后不应继续外发推送消息: %d", len(pushed))
	}

	// 切换为不推送：连接失效，且不能连接
	cfg.Gas.PushMode = store.PushModeNone
	m.Apply(cfg)
	if err := m.ConnectPush(); err == nil || !strings.Contains(err.Error(), "未配置数据推送通道") {
		t.Fatalf("不推送模式连接应报错: %v", err)
	}

	// 重新启用 rabbitmq 后可再次连接
	cfg.Gas.PushMode = store.PushModeRabbit
	m.Apply(cfg)
	if err := m.ConnectPush(); err != nil {
		t.Fatalf("重新启用推送后应可连接: %v", err)
	}
}

// TestPushDisconnectOnNoneConfig 连接中切换为不推送配置，应自动断开
func TestPushDisconnectOnNoneConfig(t *testing.T) {
	logBus, err := logger.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer logBus.Close()

	cfg := store.Default()
	cfg.Gas = store.DefaultGas()
	m := NewManager(logBus, newTestStore(t, cfg), func() {}, nil)
	m.Apply(cfg)
	defer m.Shutdown()
	if err := m.ConnectPush(); err != nil {
		t.Fatal(err)
	}
	cfg.Gas.PushMode = store.PushModeNone
	m.Apply(cfg)
	if m.PushConnected() {
		t.Fatal("切换为不推送后连接状态应复位")
	}
}

// pushOK 推送通道尚未接入实际网络发送时返回 ErrNotImplemented，视为已处理
func pushOK(err error) bool {
	return err == nil || errors.Is(err, ErrNotImplemented)
}
