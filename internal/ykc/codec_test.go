package ykc

import (
	"encoding/hex"
	"testing"
	"time"
)

// 真实桩上送报文（取自现场充电日志），用于校验帧编解码与 CRC 实现
var realFrames = []struct {
	hex     string
	cmd     byte
	bodyLen int
}{
	// 心跳：68 0D FF FF 00 03 37000005270004 01 00 F6 3D
	{"680DFFFF0003370000052700040100F63D", CmdHeartbeat, 9},
	// 心跳（枪 2）
	{"680D00000003370000052700040200F526", CmdHeartbeat, 9},
	// BMS 需求与输出
	{"6830C33C00233700000527000501261009231255808237000005270005010410880E02E10E870E8E11631200B40E830E2E000C72", 0x23, 44},
	// 实时数据（67 字节消息体，桩侧多带了 V2.1 扩展字段）
	{"6847CA3E0013370000052700050126100923125580823700000527000501030201BB0E1D0143000000000000000063582F0012005AF703005AF703005034030000005A00628DDF06008DEE", CmdRealTimeData, 67},
}

func decodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex 解码失败: %v", err)
	}
	return b
}

func TestCRC16Modbus(t *testing.T) {
	for _, tc := range realFrames {
		raw := decodeHex(t, tc.hex)
		want := uint16(raw[len(raw)-2]) | uint16(raw[len(raw)-1])<<8
		if got := CRC16Modbus(raw[2 : len(raw)-2]); got != want {
			t.Fatalf("CRC 不匹配: 期望 %04X 实际 %04X (%s)", want, got, tc.hex)
		}
	}
}

func TestDecodeRealFrame(t *testing.T) {
	for _, tc := range realFrames {
		raw := decodeHex(t, tc.hex)
		f, n, err := (&specV15).Decode(raw)
		if err != nil {
			t.Fatalf("解码失败: %v (%s)", err, tc.hex)
		}
		if n != len(raw) {
			t.Fatalf("消耗字节数不符: %d != %d", n, len(raw))
		}
		if f.Cmd != tc.cmd {
			t.Fatalf("命令码不符: 期望 %02X 实际 %02X", tc.cmd, f.Cmd)
		}
		if len(f.Body) != tc.bodyLen {
			t.Fatalf("消息体长度不符: 期望 %d 实际 %d", tc.bodyLen, len(f.Body))
		}
		// Raw 必须是完整原始帧字节（含起始符/长度/校验），供下行日志按字节核对序号回显
		if ToHex(f.Raw) != tc.hex {
			t.Fatalf("Raw 原始帧不符: 期望 %s 实际 %s", tc.hex, ToHex(f.Raw))
		}
		// 序列号按小端解析（与服务端 writeShortLE 回写一致）
		if f.Seq != U16LE(raw[2:4]) {
			t.Fatalf("序列号应按小端解析: 期望 %04X 实际 %04X", U16LE(raw[2:4]), f.Seq)
		}
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	for _, spec := range AllSpecs() {
		body := make([]byte, 40)
		for i := range body {
			body[i] = byte(i)
		}
		raw := spec.Encode(0x1234, CmdHeartbeat, body, time.Now())
		// 上行序列号按小端写入
		headerLen := 1 + spec.LengthFieldLen
		if raw[headerLen] != 0x34 || raw[headerLen+1] != 0x12 {
			t.Fatalf("%s 上行序列号应为小端", spec.Code)
		}
		// 下行帧序列号同样按小端回写（与上行字节序一致），构造后验证解码
		down := append([]byte(nil), raw...)
		crc := CRC16Modbus(down[headerLen : len(down)-2])
		down[len(down)-2] = byte(crc)
		down[len(down)-1] = byte(crc >> 8)

		f, n, err := spec.Decode(down)
		if err != nil {
			t.Fatalf("%s 解码失败: %v", spec.Code, err)
		}
		if n != len(down) || f.Cmd != CmdHeartbeat || f.Seq != 0x1234 {
			t.Fatalf("%s 回环校验失败: n=%d cmd=%02X seq=%04X", spec.Code, n, f.Cmd, f.Seq)
		}
		if len(f.Body) != len(body) {
			t.Fatalf("%s 消息体长度不符", spec.Code)
		}
		for i := range body {
			if f.Body[i] != body[i] {
				t.Fatalf("%s 消息体内容不符", spec.Code)
			}
		}
	}
}

func TestBcd(t *testing.T) {
	if got := BcdEncode("37000005270005", 7); ToHex(got) != "37000005270005" {
		t.Fatalf("BCD 编码错误: %s", ToHex(got))
	}
	if got := BcdDecode(decodeHex(t, "37000005270005")); got != "37000005270005" {
		t.Fatalf("BCD 解码错误: %s", got)
	}
	if got := ToHex(BcdEncode("123", 4)); got != "00000123" {
		t.Fatalf("BCD 右对齐错误: %s", got)
	}
}

func TestCP56(t *testing.T) {
	want := time.Date(2026, 10, 10, 9, 30, 45, 0, time.Local)
	raw := EncodeCP56(want)
	got, err := DecodeCP56(raw)
	if err != nil {
		t.Fatalf("CP56 解码失败: %v", err)
	}
	if !got.Equal(want) {
		t.Fatalf("CP56 回环失败: 期望 %v 实际 %v", want, got)
	}
}

func TestTradeBodyLength(t *testing.T) {
	rec := TradeRecord{
		TradeNo: "37000005270005012610092312558082",
		PileNo:  "37000005270005",
		GunNo:   1,
		Rates:   []RateAmount{{}, {}, {}, {}},
	}
	if n := len(buildTradeV15(rec)); n != 158 {
		t.Fatalf("0x3B 消息体长度应为 158，实际 %d", n)
	}
	if n := len(buildTradeV17(rec)); n != 201 {
		t.Fatalf("0x3D(V1.7) 消息体长度应为 201，实际 %d", n)
	}
	rec.Rates = append(rec.Rates, RateAmount{})
	if n := len(buildTradeV17(rec)); n != 217 {
		t.Fatalf("0x3D(V1.7 深谷) 消息体长度应为 217，实际 %d", n)
	}
	if n := len(buildTradeV21(rec)); n != 330+16*5 {
		t.Fatalf("0x3D(V2.1) 消息体长度不符: %d", n)
	}
}

func TestRealTimeBodyLength(t *testing.T) {
	d := RealTimeData{TradeNo: "1234", PileNo: "37000005270005"}
	if n := len((&specV15).BuildRealTimeData(d)); n != 60 {
		t.Fatalf("V1.5 实时数据应为 60B，实际 %d", n)
	}
	if n := len((&specV21).BuildRealTimeData(d)); n != 67 {
		t.Fatalf("V2.1 实时数据应为 67B，实际 %d", n)
	}
}

func TestLoginBodyLength(t *testing.T) {
	info := LoginInfo{PileNo: "37000005270005", GunCount: 2}
	if n := len((&specV15).BuildLogin(info)); n != 30 {
		t.Fatalf("V1.5 登录应为 30B，实际 %d", n)
	}
	if n := len((&specV18).BuildLogin(info)); n != 127 {
		t.Fatalf("V1.8 登录应为 127B，实际 %d", n)
	}
	if n := len((&specV21).BuildLogin(info)); n != 148 {
		t.Fatalf("V2.1 登录应为 148B，实际 %d", n)
	}
}

func TestApplyChargeBodyLength(t *testing.T) {
	body := BuildApplyCharge(ApplyCharge{PileNo: "37000005270005", GunNo: 1, StartType: StartTypeCard, CardNo: "88888888"})
	if n := len(body); n != 51 {
		t.Fatalf("0x31 申请启动充电应为 51B（无交易流水号），实际 %d", n)
	}
	if ToHex(body[:7]) != "37000005270005" {
		t.Fatalf("桩号编码错误: %s", ToHex(body[:7]))
	}
	if body[7] != 1 || body[8] != StartTypeCard {
		t.Fatalf("枪号/启动方式编码错误: 枪号=%d 启动方式=%d", body[7], body[8])
	}
}

func TestToWireCurrent(t *testing.T) {
	if got := ToWireCurrent(250); got != 6500 {
		t.Fatalf("250A 电流报文值应为 6500，实际 %d", got)
	}
	if got := ToWireCurrent(0); got != 4000 {
		t.Fatalf("0A 电流报文值应为 4000，实际 %d", got)
	}
}

func TestBmsFrameBodyLength(t *testing.T) {
	tradeNo := "37000005270005012610092312558082"
	pileNo := "37000005270005"
	bms := BmsInfo{
		BmsVersion: [3]byte{0x01, 0x01, 0x02}, BatteryType: 0x03,
		RatedCapacity: 150, RatedVoltage: 400, Manufacturer: "CATL",
		GroupNo: 1, ProduceYear: 2024, ProduceMonth: 1, ProduceDay: 1,
		ChargeTimes: 0, Ownership: 0x01, BmsSoftVer: "BMS1.0.0",
	}
	if n := len(BuildHandshake(Handshake{BmsInfo: bms, TradeNo: tradeNo, PileNo: pileNo, GunNo: 1})); n != 73 {
		t.Fatalf("0x15 充电握手应为 73B，实际 %d", n)
	}
	if n := len(BuildParamConfig(ParamConfig{TradeNo: tradeNo, PileNo: pileNo, GunNo: 1})); n != 45 {
		t.Fatalf("0x17 参数配置应为 45B，实际 %d", n)
	}
	if n := len(BuildBmsQa(BmsQa{TradeNo: tradeNo, PileNo: pileNo, GunNo: 1})); n != 44 {
		t.Fatalf("0x23 BMS需求应为 44B，实际 %d", n)
	}
	if n := len(BuildBmsStatus(BmsStatus{TradeNo: tradeNo, PileNo: pileNo, GunNo: 1, MaxCellNo: 1, MaxTempNo: 1, MinTempNo: 1})); n != 31 {
		t.Fatalf("0x25 BMS信息应为 31B，实际 %d", n)
	}
	if n := len(BuildChargeFinish(ChargeFinish{TradeNo: tradeNo, PileNo: pileNo, GunNo: 1})); n != 39 {
		t.Fatalf("0x19 充电结束应为 39B，实际 %d", n)
	}
	if n := len(BuildBmsStop(tradeNo, pileNo, 1, 0x01, 0x0001, 0x01)); n != 28 {
		t.Fatalf("0x1D BMS中止应为 28B，实际 %d", n)
	}
	if n := len(BuildMotorStop(tradeNo, pileNo, 1, 0x01, 0x0001, 0x01)); n != 28 {
		t.Fatalf("0x21 充电机中止应为 28B，实际 %d", n)
	}
	if n := len(BuildError(tradeNo, pileNo, 1, [8]byte{})); n != 32 {
		t.Fatalf("0x1B 错误报文应为 32B，实际 %d", n)
	}
	if n := len(BuildMotorStart(MotorStart{BmsInfo: bms, TradeNo: tradeNo, PileNo: pileNo, GunNo: 1})); n != 83 {
		t.Fatalf("0x4F 充电机启动完成应为 83B，实际 %d", n)
	}
	if n := len(BuildVinUpload(pileNo, 1, "LSVAU2180N2183294", time.Now())); n != 32 {
		t.Fatalf("0xA9 VIN上报应为 32B，实际 %d", n)
	}
	if n := len(BuildDeviceError(DeviceError{PileNo: pileNo, GunNo: 1, ErrorType: 0x04, ErrorCode: 0x0001})); n != 18 {
		t.Fatalf("0x50 设备故障应为 18B，实际 %d", n)
	}
	if n := len(BuildLockUp(pileNo, 1, 0, 0, 0, 0)); n != 16 {
		t.Fatalf("0x61 地锁数据应为 16B，实际 %d", n)
	}
	if n := len(BuildQrSendAck(pileNo, 1, 0x01)); n != 9 {
		t.Fatalf("0x9B 二维码应答应为 9B，实际 %d", n)
	}
}

func TestDeepValleyTrade(t *testing.T) {
	rec := TradeRecord{
		TradeNo: "37000005270005012610092312558082",
		PileNo:  "37000005270005",
		GunNo:   1,
		Rates:   []RateAmount{{}, {}, {}, {}, {}},
	}
	if n := len(buildTradeV15DeepValley(rec)); n != 174 {
		t.Fatalf("0xB3 交易记录(深谷)应为 174B，实际 %d", n)
	}
	if cmd := (&specV15).TradeCmdFor(5); cmd != CmdTradeDeepValley {
		t.Fatalf("V1.5 深谷交易帧应为 0xB3，实际 0x%02X", cmd)
	}
	if cmd := (&specV15).TradeCmdFor(4); cmd != CmdTradeUp {
		t.Fatalf("V1.5 普通交易帧应为 0x3B，实际 0x%02X", cmd)
	}
}

func TestParseQrPrefix(t *testing.T) {
	pileNo := "37000005270005"
	prefix := "https://xxx.com?No=37000005270005"
	body := append(BcdEncode(pileNo, 7), 0x00, byte(len(prefix)))
	body = append(body, []byte(prefix)...)

	gotPrefix, gotFormat := ParseQrPrefix(body)
	if gotFormat != 0x00 {
		t.Fatalf("二维码格式应为 0x00，实际 0x%02X", gotFormat)
	}
	if gotPrefix != prefix {
		t.Fatalf("二维码前缀不符：期望 %q 实际 %q", prefix, gotPrefix)
	}

	// 前缀长度字段被篡改为超过实际长度时，应按剩余字节截断而非越界
	bad := append(BcdEncode(pileNo, 7), 0x01, 0xFF)
	bad = append(bad, []byte("abc")...)
	gotPrefix, gotFormat = ParseQrPrefix(bad)
	if gotFormat != 0x01 {
		t.Fatalf("二维码格式应为 0x01，实际 0x%02X", gotFormat)
	}
	if gotPrefix != "abc" {
		t.Fatalf("超长长度应截断为实际内容，实际 %q", gotPrefix)
	}

	// 长度不足时返回空前缀
	if p, _ := ParseQrPrefix([]byte{0x01, 0x02, 0x03}); p != "" {
		t.Fatalf("短报文应返回空前缀，实际 %q", p)
	}
}

func TestParseQrSend(t *testing.T) {
	url := "http://www.baidu.com"

	// 0x9C：枪号(1) + URL 长度(2B 小端) + URL
	body := []byte{0x01, byte(len(url)), byte(len(url) >> 8)}
	body = append(body, []byte(url)...)
	gunNo, got := ParseQrSend(body)
	if gunNo != 0x01 {
		t.Fatalf("0x9C 枪号应为 0x01，实际 0x%02X", gunNo)
	}
	if got != url {
		t.Fatalf("0x9C URL 不符：期望 %q 实际 %q", url, got)
	}

	// 0x9E：桩编号(7B BCD) + 枪号(1) + URL 长度(2B 小端) + URL
	pileNo := "32010200000001"
	body2 := append(BcdEncode(pileNo, 7), 0x02, byte(len(url)), byte(len(url)>>8))
	body2 = append(body2, []byte(url)...)
	gotPile, gotGun, gotURL := ParseQrSend2(body2)
	if gotPile != pileNo {
		t.Fatalf("0x9E 桩号不符：期望 %s 实际 %s", pileNo, gotPile)
	}
	if gotGun != 0x02 {
		t.Fatalf("0x9E 枪号应为 0x02，实际 0x%02X", gotGun)
	}
	if gotURL != url {
		t.Fatalf("0x9E URL 不符：期望 %q 实际 %q", url, gotURL)
	}

	// 短报文返回零值
	if g, u := ParseQrSend([]byte{0x01}); g != 0 || u != "" {
		t.Fatalf("0x9C 短报文应返回零值，实际 枪号 %d URL %q", g, u)
	}
	if pn, g, u := ParseQrSend2([]byte{0x01, 0x02, 0x03}); pn != "" || g != 0 || u != "" {
		t.Fatalf("0x9E 短报文应返回零值，实际 桩号 %q 枪号 %d URL %q", pn, g, u)
	}
}

func TestParseBillingModel(t *testing.T) {
	// 日志中的真实下行 0x0A 计费模型应答帧：4 段尖峰平谷（默认 / 自定义电价），
	// 以及 V1.x 帧头下携带 V2.1 可变费率数量(3 段)的应答帧。
	cases := []struct {
		name     string
		hex      string
		sections []float64
		rate0    byte
		rate47   byte
	}{
		{
			name:     "默认尖峰平谷4段",
			hex:      "685E0400000A202605010000010100C0D40100409C0000A0860100409C000080380100409C000050C30000409C0000000303030303030303030303030303020201010101010101020202020201010101010101010101000000000101010103030E6B",
			sections: []float64{1.6, 1.4, 1.2, 0.9},
			rate0:    3,
			rate47:   3,
		},
		{
			name:     "自定义尖峰平谷4段",
			hex:      "685E0005000A370000052700070100E2AD0100504600004C7601005046000074F4000050460000B0720000504600000002020202020202020202020202020202020202020303030303030303030302020101000000000101010102020202020226BC",
			sections: []float64{1.2805, 1.1382, 0.8058, 0.4736},
			rate0:    2,
			rate47:   2,
		},
		{
			name:     "V1.x帧头可变费率3段",
			hex:      "68570000000A37000100010001010003A00F000058920100A00F000058920100A00F000040960100000101010101010101010101010101010101010101010101010101010101010101010101010101010101010202020303034C92",
			sections: []float64{1.07, 1.07, 1.08},
			rate0:    1,
			rate47:   3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := decodeHex(t, tc.hex)
			f, n, err := (&specV15).Decode(raw)
			if err != nil {
				t.Fatalf("拆帧失败: %v", err)
			}
			if n != len(raw) {
				t.Fatalf("消耗字节数不符: %d", n)
			}
			m := (&specV15).ParseBillingModel(f.Body)
			if m.ModelNo != 0x0100 {
				t.Fatalf("模型编号应为 0x0100，实际 0x%04X", m.ModelNo)
			}
			if len(m.Sections) != len(tc.sections) {
				t.Fatalf("费率段数应为 %d，实际 %d", len(tc.sections), len(m.Sections))
			}
			for i, want := range tc.sections {
				got := m.Sections[i].Price()
				if diff := got - want; diff > 1e-9 || diff < -1e-9 {
					t.Fatalf("段 %d 单价应为 %.5f，实际 %.5f", i, want, got)
				}
			}
			if m.LossRatio != 0 || len(m.RateIndex) != 48 {
				t.Fatalf("计损比例/时段索引不符: loss=%d rateIndex=%d", m.LossRatio, len(m.RateIndex))
			}
			if m.RateIndex[0] != tc.rate0 || m.RateIndex[47] != tc.rate47 {
				t.Fatalf("时段索引不符: 首=%d 末=%d", m.RateIndex[0], m.RateIndex[47])
			}
		})
	}
}

func TestParseBillingModelDeepValley(t *testing.T) {
	// 0x0B / 0x85 深谷 5 段：尖峰平谷深谷，48 时段索引 0~4
	body := append(BcdEncode("37000100010001", 7), 0x01, 0x00)
	for _, p := range [][2]float64{{1.2, 0.4}, {1.0, 0.4}, {0.8, 0.4}, {0.5, 0.4}, {0.3, 0.4}} {
		body = append(body, u32(ToWirePrice(p[0]))...)
		body = append(body, u32(ToWirePrice(p[1]))...)
	}
	body = append(body, 0x00)
	indexes := make([]byte, 48)
	for i := range indexes {
		if i < 12 {
			indexes[i] = 4
		} else {
			indexes[i] = 3
		}
	}
	body = append(body, indexes...)

	m := (&specV15).ParseBillingModel(body)
	if len(m.Sections) != 5 || m.RateIndex[0] != 4 || m.RateIndex[12] != 3 {
		t.Fatalf("深谷计费模型解析不符: %+v", m)
	}
	if got, want := m.Describe(), "尖:1.6 峰:1.4 平:1.2 谷:0.9 深谷:0.7"; got != want {
		t.Fatalf("描述不符: 期望 %q 实际 %q", want, got)
	}
	if got := m.PriceAt(time.Date(2026, 12, 30, 2, 0, 0, 0, time.Local)); got < 0.7-1e-9 || got > 0.7+1e-9 {
		t.Fatalf("深谷时段价格应为 0.7，实际 %v", got)
	}
}

func TestRemoteChargeAckTradeNo(t *testing.T) {
	// 标准 0x34 报文：16B 流水号（32 位）+ 7B 桩编号 + 枪号 + 20B 固定尾部，共 44B
	full := append([]byte{}, BcdEncode("00000202612312138459084750327810", 16)...)
	full = append(full, BcdEncode("37000100010001", 7)...)
	full = append(full, 0x01)
	full = append(full, make([]byte, 20)...)
	if !ValidRemoteChargeBody(CmdRemoteCharge, full) {
		t.Fatal("标准 44B 0x34 报文应合法")
	}
	rc := ParseRemoteCharge(full)
	if rc.TradeNo != "00000202612312138459084750327810" || rc.PileNo != "37000100010001" || rc.GunNo != 1 {
		t.Fatalf("标准 16B 流水号解析不符: %+v", rc)
	}
	ack := BuildRemoteStartAck(rc.TradeNo, rc.PileNo, rc.GunNo, 0x01, 0x00)
	if len(ack) != 26 {
		t.Fatalf("0x33 消息体应为 26B，实际 %d", len(ack))
	}
	if got := BcdDecode(ack[:16]); got != rc.TradeNo {
		t.Fatalf("0x33 流水号应原样回显: 期望 %s 实际 %s", rc.TradeNo, got)
	}

	// 14B 短流水号（42B 报文）不满足 16B BCD 规范，应判为非法（模拟器不响应、不补 0）
	short, err := hex.DecodeString("020261231213845039566238924937000100010001010000000000000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if ValidRemoteChargeBody(CmdRemoteCharge, short) {
		t.Fatal("42B 非标 0x34 报文应判为非法")
	}
}
