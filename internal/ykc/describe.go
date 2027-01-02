package ykc

import (
	"fmt"
	"strings"
)

type bitField struct {
	mask byte
	name string
}

// DescribeFrame 按帧类型解析消息体，返回用于界面上日志展示的关键字段摘要。
// 解析失败或字段不足时按实际可读内容输出，绝不 panic；未知帧返回空串。
func (v *Spec) DescribeFrame(cmd byte, body []byte) string {
	switch cmd {
	case CmdLogin:
		return describeLogin(v, body)
	case CmdLoginAck:
		ack := ParseLoginAck(body)
		s := "桩号=" + ack.PileNo + " 结果=" + resultText(ack.Result)
		if !ack.Time.IsZero() {
			s += " 系统时间=" + ack.Time.Format("2006-01-02 15:04:05")
		}
		return s
	case CmdHeartbeat, CmdHeartbeatAck:
		return "桩号=" + BcdDecode(at(body, 0, 7)) +
			" 枪号=" + byteStr(atByte(body, 7)) +
			" 枪状态=" + hexByte(atByte(body, 8))
	case CmdBillingVerify:
		if len(body) < 9 {
			return ""
		}
		return "桩号=" + BcdDecode(body[:7]) + " 模型编号=" + uint16Str(U16BE(body[7:9]))
	case CmdBillingVerifyAck:
		modelNo, result := ParseBillingVerifyAck(body)
		return "桩号=" + BcdDecode(at(body, 0, 7)) + " 模型编号=" + uint16Str(modelNo) +
			" 验证结果=" + byteStr(result)
	case CmdBillingModel:
		s := "桩号=" + BcdDecode(at(body, 0, 7))
		if len(body) >= 9 {
			s += " 模型编号=" + uint16Str(U16BE(body[7:9]))
		}
		return s
	case CmdBillingModelAck, CmdBillingModelAckDV, CmdBillingSetting, CmdBillingSettingDV:
		m := v.ParseBillingModel(body)
		return "桩号=" + BcdDecode(at(body, 0, 7)) + " 模型编号=" + uint16Str(m.ModelNo) +
			" 计损比例=" + byteStr(int(m.LossRatio)) + "% 费率段=" + m.Describe()
	case CmdReadRealTime:
		pileNo, gunNo := ParseReadRealTime(body)
		return "桩号=" + pileNo + " 枪号=" + byteStr(int(gunNo))
	case CmdRealTimeData:
		return describeRealTime(v, body)
	case CmdHandshake:
		return describeHandshake(body)
	case CmdParamConfig:
		return describeParamConfig(body)
	case CmdChargeFinish:
		return describeChargeFinish(body)
	case CmdBmsStop, CmdMotorStop:
		return describeStopFrame(cmd, body)
	case CmdBmsQa:
		return describeBmsQa(body)
	case CmdBmsStatus:
		return describeBmsStatus(body)
	case CmdApplyCharge, CmdApplyCharge2:
		return describeApplyCharge(body)
	case CmdApplyChargeAck, CmdApplyCharge2Ack:
		ack := ParseApplyChargeAck(body)
		s := "流水号=" + ack.TradeNo + " 桩号=" + ack.PileNo + " 枪号=" + byteStr(int(ack.GunNo))
		if ack.CardNo != "" {
			s += " 卡号=" + ack.CardNo
		}
		s += " 余额=" + feeStr(ack.Balance)
		if ack.MaxPower > 0 {
			s += " 最大功率=" + floatStr(float64(ack.MaxPower), 1) + "kW"
		}
		return s + " 鉴权标志=" + hexByte(ack.AuthFlag) + " 失败原因=" + byteStr(int(ack.FailReason))
	case CmdRemoteChargeAck, CmdRemoteCharge2Ack:
		s := "流水号=" + BcdDecode(at(body, 0, 16)) + " 桩号=" + BcdDecode(at(body, 16, 7)) +
			" 枪号=" + byteStr(atByte(body, 23))
		if len(body) >= 26 {
			s += " 启动结果=" + (map[bool]string{true: "成功", false: "失败"}[body[24] == 0x01]) +
				"(" + hexByte(body[24]) + ") 失败原因=" + byteStr(int(body[25]))
		}
		return s
	case CmdRemoteCharge, CmdRemoteCharge2:
		return describeRemoteCharge(cmd, body)
	case CmdRemoteStopAck:
		s := "桩号=" + BcdDecode(at(body, 0, 7)) + " 枪号=" + byteStr(atByte(body, 7))
		if len(body) >= 10 {
			s += " 停止结果=" + (map[bool]string{true: "成功", false: "失败"}[body[8] == 0x01]) +
				"(" + hexByte(body[8]) + ") 失败原因=" + byteStr(int(body[9]))
		}
		return s
	case CmdRemoteStop:
		pileNo, gunNo := ParseRemoteStop(body)
		return "桩号=" + pileNo + " 枪号=" + byteStr(int(gunNo))
	case CmdTradeUp, CmdTradeUp2, CmdTradeDeepValley:
		return describeTrade(v, cmd, body)
	case CmdTradeAck:
		tradeNo, result := ParseTradeAck(body)
		return "流水号=" + tradeNo + " 确认结果=" + byteStr(int(result))
	case CmdMotorStart:
		return describeMotorStart(body)
	case CmdDeviceError, CmdDeviceErrorReset:
		s := "桩号=" + BcdDecode(at(body, 0, 7)) + " 枪号=" + byteStr(atByte(body, 7)) +
			" 故障类型=" + hexByte(atByte(body, 8)) + " 故障编码=" + hexU16(at(body, 9, 2))
		if len(body) >= 18 {
			if t, err := DecodeCP56(body[11:18]); err == nil {
				s += " 时间=" + t.Format("2006-01-02 15:04:05")
			}
		}
		return s
	case CmdVinUpload:
		pileNo := BcdDecode(at(body, 0, 7))
		s := "桩号=" + pileNo + " 枪号=" + byteStr(atByte(body, 7)) + " VIN=" + reverseASCII(at(body, 8, 17))
		if len(body) >= 32 {
			if t, err := DecodeCP56(body[25:32]); err == nil {
				s += " 时间=" + t.Format("2006-01-02 15:04:05")
			}
		}
		return s
	case CmdQrPrefix:
		prefix, format := ParseQrPrefix(body)
		return "桩号=" + BcdDecode(at(body, 0, 7)) + " 格式=" + byteStr(int(format)) + " 前缀=" + prefix
	case CmdQrSend:
		gunNo, url := ParseQrSend(body)
		return "枪号=" + byteStr(int(gunNo)) + " 二维码=" + url
	case CmdQrSend2:
		pileNo, gunNo, url := ParseQrSend2(body)
		return "桩号=" + pileNo + " 枪号=" + byteStr(int(gunNo)) + " 二维码=" + url
	case CmdQrSendAck:
		return "桩号=" + BcdDecode(at(body, 0, 7)) + " 枪号=" + byteStr(atByte(body, 7)) +
			" 结果=" + byteStr(atByte(body, 8))
	case CmdTimeSync:
		pileNo, t := ParseTimeSync(body)
		s := "桩号=" + pileNo
		if !t.IsZero() {
			s += " 平台时间=" + t.Format("2006-01-02 15:04:05")
		}
		return s
	case CmdTimeSyncAck:
		s := "桩号=" + BcdDecode(at(body, 0, 7))
		if len(body) >= 14 {
			if t, err := DecodeCP56(body[7:14]); err == nil {
				s += " 桩时间=" + t.Format("2006-01-02 15:04:05")
			}
		}
		return s
	}
	return ""
}

func describeLogin(v *Spec, body []byte) string {
	off := 0
	if v.LoginKind >= 1 {
		off += 88
	}
	if len(body) < off+26 {
		return ""
	}
	pileNo := BcdDecode(body[off : off+7])
	off += 7
	pileType := body[off]
	gunCount := body[off+1]
	off += 2
	ver := v.ProtocolVersionBytes()
	var verDesc string
	if len(ver) == 1 {
		verDesc = string(v.Code) + "(" + hexByte(atByte(body, off)) + ")"
	} else {
		verDesc = string(v.Code) + "(" + BcdDecode(at(body, off, 3)) + ")"
	}
	off += len(ver)
	prog := trimASCII(at(body, off, 8))
	off += 8
	netType := atByte(body, off)
	off++
	sim := BcdDecode(at(body, off, 10))
	off += 10
	supplier := atByte(body, off)
	off++
	s := "桩号=" + pileNo +
		" 桩类型=" + map[bool]string{true: "交流", false: "直流"}[pileType == 1] +
		" 枪数=" + byteStr(int(gunCount)) +
		" 协议版本=" + verDesc +
		" 程序版本=" + prog +
		" 网络类型=" + byteStr(int(netType)) +
		" SIM=" + sim +
		" 运营商=" + byteStr(int(supplier))
	if v.LoginKind >= 1 {
		s += " Token=" + BcdDecode(at(body, off, 7))
		off += 7
	}
	if v.LoginKind >= 2 {
		s += " 手机号=" + trimASCII(at(body, off, 11))
	}
	return s
}

func describeRealTime(v *Spec, body []byte) string {
	if len(body) < 60 {
		return ""
	}
	s := "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 状态=" + gunStatusText(body[24]) +
		" 归位=" + byteStr(int(body[25])) +
		" 插枪=" + byteStr(int(body[26])) +
		" 电压=" + floatStr(WireVoltage(U16LE(body[27:29])), 1) + "V" +
		" 电流=" + floatStr(WireVoltage(U16LE(body[29:31])), 1) + "A" +
		" 枪温=" + intStr(WireTemp(body[31])) + "℃" +
		" SOC=" + byteStr(int(body[40])) + "%" +
		" 电池最高温=" + intStr(WireTemp(body[41])) + "℃" +
		" 充电时长=" + intStr(int(U16LE(body[42:44]))) + "min" +
		" 剩余=" + intStr(int(U16LE(body[44:46]))) + "min" +
		" 电量=" + floatStr(WireQuantity(U32LE(body[46:50])), 4) + "kWh" +
		" 计损电量=" + floatStr(WireQuantity(U32LE(body[50:54])), 4) + "kWh" +
		" 金额=" + feeStr(WireQuantity(U32LE(body[54:58]))) +
		" 故障=" + hexU16(body[58:60])
	if v.RealTimeExtra && len(body) >= 67 {
		s += " 桩体温度=" + intStr(WireTemp(body[60])) + "℃" +
			" 烟感=" + hexByte(body[61]) +
			" 电表示值=" + floatStr(float64(Bin5ToUint64(body[62:67]))/10000, 4) + "kWh"
	}
	return s
}

func describeHandshake(body []byte) string {
	if len(body) < 48 {
		return ""
	}
	s := "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" BMS版本=" + BcdDecode(body[24:27]) +
		" 电池类型=" + hexByte(body[27]) +
		" 额定容量=" + floatStr(WireVoltage(U16LE(body[28:30])), 1) + "Ah" +
		" 额定电压=" + floatStr(WireVoltage(U16LE(body[30:32])), 1) + "V" +
		" 厂商=" + trimASCII(body[32:36])
	if len(body) >= 48 {
		s += " 生产日期=" + dateStr(body[40:43])
	}
	if len(body) >= 66 {
		s += " VIN=" + trimASCII(body[48:65])
	}
	if len(body) >= 73 {
		s += " BMS软件版本=" + trimASCII(body[65:73])
	}
	return s
}

func describeParamConfig(body []byte) string {
	if len(body) < 45 {
		return ""
	}
	return "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 单体最高电压=" + floatStr(float64(U16LE(body[24:26]))/100, 2) + "V" +
		" 最高电流=" + floatStr(WireCurrent(U16LE(body[26:28])), 1) + "A" +
		" 标称总能量=" + floatStr(WireVoltage(U16LE(body[28:30])), 1) + "kWh" +
		" 最高电压=" + floatStr(WireVoltage(U16LE(body[30:32])), 1) + "V" +
		" 最高温度=" + intStr(WireTemp(body[32])) + "℃" +
		" SOC=" + floatStr(float64(U16LE(body[33:35]))/10, 1) + "%" +
		" 当前电压=" + floatStr(WireVoltage(U16LE(body[35:37])), 1) + "V" +
		" 桩最高电压=" + floatStr(WireVoltage(U16LE(body[37:39])), 1) + "V" +
		" 桩最低电压=" + floatStr(WireVoltage(U16LE(body[39:41])), 1) + "V" +
		" 桩最大电流=" + floatStr(WireCurrent(U16LE(body[41:43])), 1) + "A" +
		" 桩最小电流=" + floatStr(WireCurrent(U16LE(body[43:45])), 1) + "A"
}

func describeChargeFinish(body []byte) string {
	if len(body) < 39 {
		return ""
	}
	return "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 中止SOC=" + byteStr(int(body[24])) + "%" +
		" 单体最低电压=" + floatStr(float64(U16LE(body[25:27]))/100, 2) + "V" +
		" 单体最高电压=" + floatStr(float64(U16LE(body[27:29]))/100, 2) + "V" +
		" 最低温度=" + intStr(WireTemp(body[29])) + "℃" +
		" 最高温度=" + intStr(WireTemp(body[30])) + "℃" +
		" 累计充电时间=" + intStr(int(U16LE(body[31:33]))) + "min" +
		" 输出能量=" + floatStr(float64(U16LE(body[33:35]))/10, 1) + "kWh" +
		" 充电机编号=" + trimASCII(body[35:39])
}

func describeStopFrame(cmd byte, body []byte) string {
	if len(body) < 28 {
		return ""
	}
	reason := body[24]
	var desc string
	if cmd == CmdBmsStop {
		desc = stopBits(reason, []bitField{
			{0x03, "达到SOC目标值"}, {0x0C, "达到总电压设定值"},
			{0x30, "达到单体电压设定值"}, {0xC0, "充电机主动中止"},
		})
	} else {
		desc = stopBits(reason, []bitField{
			{0x03, "达到充电机设定条件"}, {0x0C, "人工中止"},
			{0x30, "异常中止"}, {0xC0, "BMS主动中止"},
		})
	}
	if desc == "" {
		desc = "无(" + hexByte(reason) + ")"
	} else {
		desc += "(" + hexByte(reason) + ")"
	}
	return "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 中止原因=" + desc +
		" 故障原因=" + hexU16(body[25:27]) +
		" 错误原因=" + hexByte(body[27])
}

func describeBmsQa(body []byte) string {
	if len(body) < 44 {
		return ""
	}
	return "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 需求电压=" + floatStr(WireVoltage(U16LE(body[24:26])), 1) + "V" +
		" 需求电流=" + floatStr(WireCurrent(U16LE(body[26:28])), 1) + "A" +
		" 充电模式=" + hexByte(body[28]) +
		" 测量电压=" + floatStr(WireVoltage(U16LE(body[29:31])), 1) + "V" +
		" 测量电流=" + floatStr(WireCurrent(U16LE(body[31:33])), 1) + "A" +
		" 最高单体=" + floatStr(float64(U16LE(body[33:35])&0x0FFF)/100, 2) + "V" +
		" SOC=" + byteStr(int(body[35])) + "%" +
		" 剩余时间=" + intStr(int(U16LE(body[36:38]))) + "min" +
		" 输出直流电压=" + floatStr(WireVoltage(U16LE(body[38:40])), 1) + "V" +
		" 输出电流=" + floatStr(WireCurrent(U16LE(body[40:42])), 1) + "A" +
		" 累计充电时间=" + intStr(int(U16LE(body[42:44]))) + "min"
}

func describeBmsStatus(body []byte) string {
	if len(body) < 31 {
		return ""
	}
	return "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 最高单体编号=" + byteStr(int(body[24])+1) +
		" 最高温度=" + intStr(WireTemp(body[25])) + "℃" +
		" 最高温度点=" + byteStr(int(body[26])+1) +
		" 最低温度=" + intStr(WireTemp(body[27])) + "℃" +
		" 最低温度点=" + byteStr(int(body[28])+1)
}

func describeApplyCharge(body []byte) string {
	if len(body) < 51 {
		return "桩号=" + BcdDecode(at(body, 0, 7))
	}
	startType := body[8]
	s := "桩号=" + BcdDecode(body[0:7]) +
		" 枪号=" + byteStr(int(body[7])) +
		" 启动方式=" + startTypeText(startType) +
		" 是否需要密码=" + byteStr(int(body[9])) +
		" 账号/卡号=" + trimASCII(body[10:18])
	if startType == StartTypeVin {
		s += " VIN=" + reverseASCII(body[34:51])
	}
	return s
}

func describeRemoteCharge(cmd byte, body []byte) string {
	rc := ParseRemoteCharge(body)
	if rc.TradeNo == "" {
		return ""
	}
	s := "流水号=" + rc.TradeNo +
		" 桩号=" + rc.PileNo +
		" 枪号=" + byteStr(int(rc.GunNo)) +
		" 逻辑卡号=" + rc.CardNo +
		" 物理卡号=" + fmt.Sprintf("%d", rc.PhyCard) +
		" 余额=" + feeStr(rc.Balance)
	if cmd == CmdRemoteCharge2 {
		if len(body) >= 46 {
			s += " 最大功率=" + floatStr(float64(U16LE(body[44:46])), 1) + "kW"
		}
		if len(body) >= 51 {
			s += " SOC限制=" + byteStr(int(body[46])) + "%" +
				" 电量限制=" + floatStr(WireQuantity(U32LE(body[47:51])), 4) + "kWh"
		}
	}
	return s
}

func describeTrade(v *Spec, cmd byte, body []byte) string {
	// 尾部固定字段：电表起止(5+5) 总电量(4) 计损电量(4) 金额(4)
	// VIN(17) 交易类型(1) 交易时间(7) 停止原因(1) 卡号(8)，共 56 字节。
	if len(body) < 80 {
		return ""
	}
	off := tradeFixedOffset(v, cmd, body)
	if off < 0 || off+56 > len(body) {
		return ""
	}
	tail := body[off : off+56]
	s := "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23]))
	if t, err := DecodeCP56(body[24:31]); err == nil {
		s += " 开始=" + t.Format("2006-01-02 15:04:05")
	}
	if t, err := DecodeCP56(body[31:38]); err == nil {
		s += " 结束=" + t.Format("2006-01-02 15:04:05")
	}
	s += " 电表起=" + floatStr(float64(Bin5ToUint64(tail[0:5]))/10000, 4) +
		" 电表止=" + floatStr(float64(Bin5ToUint64(tail[5:10]))/10000, 4) +
		" 总电量=" + floatStr(WireQuantity(U32LE(tail[10:14])), 4) + "kWh" +
		" 计损电量=" + floatStr(WireQuantity(U32LE(tail[14:18])), 4) + "kWh" +
		" 金额=" + feeStr(WireQuantity(U32LE(tail[18:22]))) +
		" VIN=" + trimASCII(tail[22:39]) +
		" 交易类型=" + hexByte(tail[39]) +
		" 停止原因=" + StopReasonDesc(tail[47])
	if t, err := DecodeCP56(tail[40:47]); err == nil {
		s += " 交易时间=" + t.Format("2006-01-02 15:04:05")
	}
	return s
}

func describeMotorStart(body []byte) string {
	if len(body) < 83 {
		return ""
	}
	s := "流水号=" + BcdDecode(body[0:16]) +
		" 桩号=" + BcdDecode(body[16:23]) +
		" 枪号=" + byteStr(int(body[23])) +
		" 启动结果=" + hexByte(body[24]) +
		" 失败原因=" + hexU16(body[25:27]) +
		" 电表示值=" + floatStr(float64(Bin5ToUint64(body[27:32]))/10000, 4) + "kWh"
	return s + " VIN=" + trimASCII(body[58:75])
}

// ---------------- 描述格式化辅助 ----------------

// at 截取 body 的安全片段，越界返回 nil
func at(b []byte, off, n int) []byte {
	if off < 0 || n <= 0 || off+n > len(b) {
		return nil
	}
	return b[off : off+n]
}

func atByte(b []byte, off int) byte {
	if off < 0 || off >= len(b) {
		return 0
	}
	return b[off]
}

func trimASCII(b []byte) string {
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

func reverseASCII(b []byte) string {
	r := make([]byte, len(b))
	for i := range b {
		r[i] = b[len(b)-1-i]
	}
	return trimASCII(r)
}

func resultText(code byte) string {
	if code == 0x00 {
		return "成功(0x00)"
	}
	return "失败(" + hexByte(code) + ")"
}

func gunStatusText(status byte) string {
	switch status {
	case GunStatusOffline:
		return "离线(0x00)"
	case GunStatusFault:
		return "故障(0x01)"
	case GunStatusIdle:
		return "空闲(0x02)"
	case GunStatusCharging:
		return "充电(0x03)"
	}
	return hexByte(status)
}

func startTypeText(t byte) string {
	switch t {
	case StartTypeCard:
		return "刷卡"
	case StartTypeAccount:
		return "账号"
	case StartTypeVin:
		return "VIN"
	}
	return hexByte(t)
}

// WireCurrent 电流报文值 → 实际值（×0.1，偏移 400A）
func WireCurrent(v uint16) float64 { return float64(v)/10 - 400 }

func stopBits(b byte, fields []bitField) string {
	var parts []string
	for _, f := range fields {
		if v := (b & f.mask) >> trailingZeros(f.mask); v == 1 {
			parts = append(parts, f.name)
		}
	}
	return strings.Join(parts, "、")
}

// trailingZeros 返回掩码最低位的位置（如 0x0C → 2）
func trailingZeros(mask byte) uint {
	var n uint
	for mask&1 == 0 {
		mask >>= 1
		n++
	}
	return n
}

func dateStr(b []byte) string {
	if len(b) < 3 {
		return ""
	}
	return fmt.Sprintf("%d-%02d-%02d", 1985+int(b[0]), b[1], b[2])
}

func byteStr(v any) string { return fmt.Sprintf("%d", v) }

func intStr(v int) string { return fmt.Sprintf("%d", v) }

func uint16Str(v uint16) string { return fmt.Sprintf("%d", v) }

func hexByte(v byte) string { return fmt.Sprintf("0x%02X", v) }

func hexU16(b []byte) string {
	if len(b) < 2 {
		return "-"
	}
	return fmt.Sprintf("0x%04X", U16LE(b))
}

func floatStr(v float64, prec int) string {
	return fmt.Sprintf("%.*f", prec, v)
}

func feeStr(v float64) string {
	return fmt.Sprintf("%.2f元", v)
}
