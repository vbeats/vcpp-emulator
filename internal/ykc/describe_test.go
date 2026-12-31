package ykc

import (
	"strings"
	"testing"
	"time"
)

func TestDescribeFrameNeverPanics(t *testing.T) {
	cmds := []byte{
		CmdLogin, CmdLoginAck, CmdHeartbeat, CmdHeartbeatAck, CmdBillingVerify, CmdBillingVerifyAck,
		CmdBillingModel, CmdBillingModelAck, CmdBillingModelAckDV, CmdReadRealTime, CmdRealTimeData,
		CmdHandshake, CmdParamConfig, CmdChargeFinish, CmdBmsStop, CmdMotorStop, CmdBmsQa, CmdBmsStatus,
		CmdApplyCharge, CmdApplyCharge2, CmdApplyChargeAck, CmdApplyCharge2Ack, CmdRemoteChargeAck,
		CmdRemoteCharge2Ack, CmdRemoteCharge, CmdRemoteCharge2, CmdRemoteStopAck, CmdRemoteStop,
		CmdTradeUp, CmdTradeUp2, CmdTradeDeepValley, CmdTradeAck, CmdMotorStart, CmdDeviceError,
		CmdDeviceErrorReset, CmdVinUpload, CmdQrPrefix, CmdQrSend, CmdQrSend2, CmdQrSendAck,
		CmdTimeSync, CmdTimeSyncAck, CmdBillingSetting, CmdBillingSettingDV,
	}
	spec := GetSpec(V21)
	for _, cmd := range cmds {
		_ = spec.DescribeFrame(cmd, nil)
		_ = spec.DescribeFrame(cmd, make([]byte, 200))
	}
}

func TestDescribeRemoteChargeAndTrade(t *testing.T) {
	tradeNo := "00000202612312138455487627137025"
	pileNo := "37000100010001"
	body := append([]byte{}, BcdEncode(tradeNo, 16)...)
	body = append(body, BcdEncode(pileNo, 7)...)
	body = append(body, 0x01)
	body = append(body, BcdEncode("0000000000000000", 8)...)
	body = append(body, u64(12345678)...)
	body = append(body, u32(1234)...)

	got := GetSpec(V15).DescribeFrame(CmdRemoteCharge, body)
	for _, want := range []string{"流水号=" + tradeNo, "桩号=" + pileNo, "枪号=1", "余额=12.34元"} {
		if !strings.Contains(got, want) {
			t.Fatalf("0x34 解析缺少 %q: %s", want, got)
		}
	}

	rec := TradeRecord{
		TradeNo: tradeNo, PileNo: pileNo, GunNo: 1,
		StartTime: time.Now().Add(-time.Hour), EndTime: time.Now(),
		Rates: []RateAmount{{Price: 1.2, Energy: 1, Amount: 1.2}}, MeterStart: 1000, MeterEnd: 1001,
		TotalEnergy: 1, LossEnergy: 1, Amount: 1.2, Vin: "LSVAU2180N2183294",
		TradeType: TradeTypeApp, TradeTime: time.Now(), StopReason: StopReasonManual,
	}
	trade := GetSpec(V15).DescribeFrame(CmdTradeUp, GetSpec(V15).BuildTrade(rec))
	for _, want := range []string{"流水号=" + tradeNo, "总电量=1.0000kWh", "金额=1.20元", "VIN=LSVAU2180N2183294", "停止原因=手动停止充电"} {
		if !strings.Contains(trade, want) {
			t.Fatalf("0x3B 解析缺少 %q: %s", want, trade)
		}
	}
}
