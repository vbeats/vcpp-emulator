package ykc

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var errIncompleteDemo = errors.New("demo 帧不完整")

func findField(res InspectResult, name string) (InspectField, bool) {
	for _, sec := range res.Sections {
		for _, f := range sec.Fields {
			if f.Name == name {
				return f, true
			}
		}
	}
	return InspectField{}, false
}

func TestInspectMessageAutoDetectV15(t *testing.T) {
	// 真实心跳报文：68 0D FF FF 00 03 37000005270004 01 00 F6 3D
	res := InspectMessage("auto", "auto", "68 0D FF FF 00 03 37 00 00 05 27 00 04 01 00 F6 3D")
	if !res.OK {
		t.Fatalf("解析失败: %s", res.Error)
	}
	if res.Protocol != "ykc" || res.Version != "V15" {
		t.Fatalf("协议/版本识别错误: %+v", res)
	}
	if !res.Detected {
		t.Fatalf("应标记为自动识别版本")
	}
	if res.Cmd != "0x03" || res.Direction != "上行" {
		t.Fatalf("帧类型/方向错误: cmd=%s dir=%s", res.Cmd, res.Direction)
	}
	if f, ok := findField(res, "桩编号"); !ok || f.Value != "37000005270004" || f.Offset != 6 || f.Length != 7 {
		t.Fatalf("桩编号字段错误: %+v", f)
	}
	if f, ok := findField(res, "枪状态"); !ok || !strings.Contains(f.Value, "离线") {
		t.Fatalf("枪状态字段错误: %+v", f)
	}
	if f, ok := findField(res, "CRC16"); !ok || !strings.Contains(f.Desc, "校验通过") {
		t.Fatalf("CRC 字段错误: %+v", f)
	}
}

func TestInspectMessageRealTimeExtra(t *testing.T) {
	// 真实实时数据报文：V1.x 帧头 + 67 字节消息体（含 V2.1 扩展字段）
	res := InspectMessage("", "", "6847CA3E0013370000052700050126100923125580823700000527000501030201BB0E1D0143000000000000000063582F0012005AF703005AF703005034030000005A00628DDF06008DEE")
	if !res.OK {
		t.Fatalf("解析失败: %s", res.Error)
	}
	if res.Cmd != "0x13" || res.CmdDesc != "上传实时监测数据" {
		t.Fatalf("帧类型错误: %s %s", res.Cmd, res.CmdDesc)
	}
	if f, ok := findField(res, "累计充电金额"); !ok || !strings.Contains(f.Value, "元") {
		t.Fatalf("金额字段错误: %+v", f)
	}
	if _, ok := findField(res, "烟感"); !ok {
		t.Fatalf("67 字节消息体应解析 V2.1 扩展字段")
	}
}

func TestInspectMessageV21AutoDetect(t *testing.T) {
	spec := GetSpec(V21)
	info := LoginInfo{
		PileNo: "37000100010001", PileType: 0, GunCount: 2,
		ProgramVer: "220422", NetType: 0, Sim: "89860123456789012345", Supplier: 0,
		Token: "12345678901234", Phone: "13800000000",
	}
	raw := spec.Encode(7, CmdLogin, spec.BuildLogin(info), time.Now())
	res := InspectMessage("auto", "", ToHex(raw))
	if !res.OK {
		t.Fatalf("解析失败: %s", res.Error)
	}
	if res.Version != "V21" || res.VersionDesc != "云快充2.1" {
		t.Fatalf("版本识别错误: %s %s", res.Version, res.VersionDesc)
	}
	if _, ok := findField(res, "发送时间"); !ok {
		t.Fatalf("V2.1 帧应解析发送时间域")
	}
	if f, ok := findField(res, "桩编号"); !ok || f.Value != "37000100010001" {
		t.Fatalf("登录桩编号解析错误: %+v", f)
	}
	if f, ok := findField(res, "手机号"); !ok || f.Value != "13800000000" {
		t.Fatalf("V2.1 手机号解析错误: %+v", f)
	}
	if f, ok := findField(res, "通信协议版本"); !ok || f.Value != "2.1.0" {
		t.Fatalf("协议版本解析错误: %+v", f)
	}
}

func TestInspectMessageV21SpecWithV1Layout(t *testing.T) {
	// 平台对 V2.1 仍按 V1.x 布局下发，显式指定 V21 时也要能解析
	raw := (&specV15).Encode(1, CmdRemoteStopAck, BuildRemoteStopAck("37000100010001", 1, 1, 0), time.Time{})
	res := InspectMessage("ykc", "V21", ToHex(raw))
	if !res.OK {
		t.Fatalf("显式 V21 + V1.x 布局应回退解析: %s", res.Error)
	}
	if res.Version != "V21" || res.Detected {
		t.Fatalf("版本标记错误: %s detected=%v", res.Version, res.Detected)
	}
	if f, ok := findField(res, "桩编号"); !ok || f.Value != "37000100010001" {
		t.Fatalf("桩编号解析错误: %+v", f)
	}
}

func TestInspectMessageTrade(t *testing.T) {
	tradeNo := "00000202612312138455487627137025"
	pileNo := "37000100010001"
	now := time.Now()
	rec := TradeRecord{
		TradeNo: tradeNo, PileNo: pileNo, GunNo: 1,
		StartTime: now.Add(-time.Hour), EndTime: now,
		Rates:      []RateAmount{{Price: 1.2, Energy: 1, Amount: 1.2}},
		MeterStart: 1000, MeterEnd: 1001, TotalEnergy: 1, LossEnergy: 1, Amount: 1.2,
		Vin: "LSVAU2180N2183294", TradeType: TradeTypeApp, TradeTime: now, StopReason: StopReasonManual,
	}
	for _, spec := range []*Spec{GetSpec(V15), GetSpec(V17), GetSpec(V21)} {
		raw := spec.Encode(2, spec.TradeCmdFor(len(rec.Rates)), spec.BuildTrade(rec), now)
		res := InspectMessage("ykc", string(spec.Code), ToHex(raw))
		if !res.OK {
			t.Fatalf("%s 交易记录解析失败: %s", spec.Code, res.Error)
		}
		if f, ok := findField(res, "总电量"); !ok || f.Value != "1.0000 kWh" {
			t.Fatalf("%s 总电量字段错误: %+v", spec.Code, f)
		}
		if f, ok := findField(res, "VIN"); !ok || f.Value != "LSVAU2180N2183294" {
			t.Fatalf("%s VIN 字段错误: %+v", spec.Code, f)
		}
		if f, ok := findField(res, "停止原因"); !ok || !strings.Contains(f.Value, "手动停止") {
			t.Fatalf("%s 停止原因字段错误: %+v", spec.Code, f)
		}
	}
}

// 计费模型时段索引应合并映射为 0~24 点连续时段并展示合计电价
func TestInspectBillingTimeRanges(t *testing.T) {
	sections := [][2]float64{{0.5, 0.1}, {0.6, 0.1}, {0.7, 0.1}, {0.8, 0.1}} // 尖 / 峰 / 平 / 谷
	body := BcdEncode("37000100010001", 7)
	body = append(body, 0x00, 0x01) // 模型编号 1（大端）
	for _, s := range sections {
		body = append(body, u32(ToWirePrice(s[0]))...)
		body = append(body, u32(ToWirePrice(s[1]))...)
	}
	body = append(body, 5) // 计损比例 5%
	var idx [48]byte
	for i := range idx {
		switch {
		case i < 12: // 00:00-06:00 谷
			idx[i] = 3
		case i < 24: // 06:00-12:00 平
			idx[i] = 2
		case i < 36: // 12:00-18:00 峰
			idx[i] = 1
		default: // 18:00-24:00 尖
			idx[i] = 0
		}
	}
	body = append(body, idx[:]...)
	raw := (&specV15).Encode(3, CmdBillingModelAck, body, time.Time{})

	res := InspectMessage("auto", "", ToHex(raw))
	if !res.OK {
		t.Fatalf("计费模型解析失败: %s", res.Error)
	}
	want := []struct {
		name string
		val  string
	}{
		{"时段电价 00:00-06:00", "谷段 0.90000 元/度（电费 0.80000 + 服务费 0.10000）"},
		{"时段电价 06:00-12:00", "平段 0.80000 元/度（电费 0.70000 + 服务费 0.10000）"},
		{"时段电价 12:00-18:00", "峰段 0.70000 元/度（电费 0.60000 + 服务费 0.10000）"},
		{"时段电价 18:00-24:00", "尖段 0.60000 元/度（电费 0.50000 + 服务费 0.10000）"},
	}
	total := 0
	for _, sec := range res.Sections {
		for _, f := range sec.Fields {
			if strings.HasPrefix(f.Name, "时段电价 ") {
				total++
				if f.Length <= 0 || f.Offset < 6 || f.Offset+f.Length > len(raw)-2 {
					t.Fatalf("时段字段偏移/长度越界: %+v", f)
				}
			}
		}
	}
	if total != len(want) {
		t.Fatalf("时段数量不符: 期望 %d 实际 %d", len(want), total)
	}
	for _, w := range want {
		f, ok := findField(res, w.name)
		if !ok || f.Value != w.val {
			t.Fatalf("时段电价解析错误 %s: %+v", w.name, f)
		}
	}
}

func TestInspectMessageUnrecognized(t *testing.T) {
	// 自动识别非云快充报文：回退原始字节视图并给出提示
	res := InspectMessage("auto", "", "48 65 6C 6C 6F")
	if !res.OK || res.Protocol != "raw" {
		t.Fatalf("其它协议解析失败: %+v", res)
	}
	if len(res.Sections) != 1 || len(res.Sections[0].Fields) != 1 {
		t.Fatalf("原始字节分组错误: %+v", res.Sections)
	}
	if res.Sections[0].Fields[0].Value != "Hello" {
		t.Fatalf("ASCII 展示错误: %+v", res.Sections[0].Fields[0])
	}

	// 自动识别非云快充报文：回退原始字节视图并给出提示
	res = InspectMessage("auto", "", "01020304")
	if !res.OK || res.Protocol != "raw" || len(res.Notes) == 0 {
		t.Fatalf("未知协议应回退原始字节视图: %+v", res)
	}
}

// 预留其它平台协议支持：注册后出现在协议列表并参与指定解析与自动识别
func TestRegisterProtocolExtensible(t *testing.T) {
	metas := InspectProtocols()
	if len(metas) == 0 || metas[0].Code != "ykc" || metas[0].Name != "云快充" || !metas[0].NeedVersion {
		t.Fatalf("默认应内置云快充协议: %+v", metas)
	}

	restore := append([]protocolInspector(nil), protocolInspectors...)
	defer func() { protocolInspectors = restore }()

	RegisterProtocol(ProtocolMeta{Code: "demo", Name: "示例协议"}, func(raw []byte, version string) (InspectResult, error) {
		if len(raw) < 2 || raw[0] != 0xAA {
			return InspectResult{}, errIncompleteDemo
		}
		out := buildRawInspect(raw)
		out.Protocol = "demo"
		out.ProtocolDesc = "示例协议"
		out.Summary = "demo 解析成功"
		return out, nil
	})

	found := false
	for _, m := range InspectProtocols() {
		if m.Code == "demo" && m.Name == "示例协议" {
			found = true
		}
	}
	if !found {
		t.Fatalf("注册后的协议未出现在列表中: %+v", InspectProtocols())
	}

	// 指定协议解析
	res := InspectMessage("demo", "", "AA 01 02")
	if !res.OK || res.Protocol != "demo" || res.Summary != "demo 解析成功" {
		t.Fatalf("指定协议解析失败: %+v", res)
	}
	// 自动识别：云快充优先，其次尝试后注册的协议
	res = InspectMessage("auto", "", "AA 01 02")
	if !res.OK || res.Protocol != "demo" {
		t.Fatalf("自动识别未命中后注册协议: %+v", res)
	}
	res = InspectMessage("demo", "", "01 02")
	if res.OK || res.Error == "" {
		t.Fatalf("协议解析失败应返回错误: %+v", res)
	}
}

func TestInspectMessageErrors(t *testing.T) {
	if res := InspectMessage("auto", "", ""); res.OK || res.Error == "" {
		t.Fatalf("空报文应报错: %+v", res)
	}
	if res := InspectMessage("auto", "", "68 0D Z1"); res.OK || !strings.Contains(res.Error, "非法字符") {
		t.Fatalf("非法字符应报错: %+v", res)
	}
	if res := InspectMessage("auto", "", "680D0"); res.OK || !strings.Contains(res.Error, "偶数") {
		t.Fatalf("奇数位应报错: %+v", res)
	}
	// CRC 错误
	if res := InspectMessage("ykc", "", "680DFFFF00033700000527000401000000"); res.OK || !strings.Contains(res.Error, "CRC") {
		t.Fatalf("CRC 错误应报错: %+v", res)
	}
	if res := InspectMessage("unknown", "", "680D"); res.OK || !strings.Contains(res.Error, "未知") {
		t.Fatalf("未知协议参数应报错: %+v", res)
	}
}

func TestDecodeHexInputVariants(t *testing.T) {
	for _, s := range []string{
		"68 0D FF", "680dff", "0x68,0x0D,0xFF", "68-0D:FF", "68\n0D\tFF",
	} {
		got, err := DecodeHexInput(s)
		if err != nil {
			t.Fatalf("%q 解析失败: %v", s, err)
		}
		if len(got) != 3 || got[0] != 0x68 || got[1] != 0x0D || got[2] != 0xFF {
			t.Fatalf("%q 解析结果错误: %v", s, got)
		}
	}
}

func TestInspectBodyFieldsNeverPanic(t *testing.T) {
	cmds := []byte{
		CmdLogin, CmdLoginAck, CmdHeartbeat, CmdHeartbeatAck, CmdBillingVerify, CmdBillingVerifyAck,
		CmdBillingModel, CmdBillingModelAck, CmdBillingModelAckDV, CmdBillingSetting, CmdBillingSettingDV,
		CmdReadRealTime, CmdRealTimeData, CmdHandshake, CmdParamConfig, CmdChargeFinish, CmdError,
		CmdBmsStop, CmdMotorStop, CmdBmsQa, CmdBmsStatus, CmdApplyCharge, CmdApplyCharge2,
		CmdApplyChargeAck, CmdApplyCharge2Ack, CmdRemoteCharge, CmdRemoteCharge2,
		CmdRemoteChargeAck, CmdRemoteCharge2Ack, CmdRemoteStop, CmdRemoteStopAck,
		CmdTradeUp, CmdTradeUp2, CmdTradeDeepValley, CmdTradeAck, CmdMotorStart,
		CmdDeviceError, CmdDeviceErrorReset, CmdVinUpload, CmdQrPrefix, CmdQrSend, CmdQrSend2,
		CmdQrSendAck, CmdTimeSync, CmdTimeSyncAck,
	}
	bodies := [][]byte{nil, {0x00}, make([]byte, 3), make([]byte, 8), make([]byte, 24), make([]byte, 60)}
	for _, spec := range AllSpecs() {
		for _, cmd := range cmds {
			for _, body := range bodies {
				b := &fieldBuilder{base: 6, body: body}
				parseBodyFields(b, spec, cmd)
			}
		}
	}
}
