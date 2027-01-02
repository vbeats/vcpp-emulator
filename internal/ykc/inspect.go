package ykc

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// InspectField 报文中解析出的单个字段
type InspectField struct {
	Name   string `json:"name"`
	Offset int    `json:"offset"` // 在完整报文中的起始偏移（从 0 开始）
	Length int    `json:"length"` // 占用字节数
	Raw    string `json:"raw"`    // 原始字节（大写十六进制，无分隔）
	Value  string `json:"value"`  // 解析后的可读值
	Desc   string `json:"desc,omitempty"`
}

// InspectSection 解析结果分组（帧结构 / 消息体字段 / 原始字节）
type InspectSection struct {
	Title  string         `json:"title"`
	Fields []InspectField `json:"fields"`
}

// InspectResult 十六进制报文解析结果
type InspectResult struct {
	OK           bool             `json:"ok"`
	Error        string           `json:"error,omitempty"`
	Protocol     string           `json:"protocol"`     // ykc / other
	ProtocolDesc string           `json:"protocolDesc"` // 云快充协议 / 其它协议
	Version      string           `json:"version,omitempty"`
	VersionDesc  string           `json:"versionDesc,omitempty"`
	Detected     bool             `json:"detected"` // 版本是否自动识别
	Direction    string           `json:"direction,omitempty"`
	Cmd          string           `json:"cmd,omitempty"`
	CmdDesc      string           `json:"cmdDesc,omitempty"`
	Summary      string           `json:"summary,omitempty"`
	Hex          string           `json:"hex"`
	ByteLen      int              `json:"byteLen"`
	Sections     []InspectSection `json:"sections"`
	Notes        []string         `json:"notes,omitempty"`
}

// ProtocolMeta 报文解析支持的平台协议（用于界面展示，新协议通过 RegisterProtocol 注册）
type ProtocolMeta struct {
	Code        string `json:"code"`        // 协议标识，如 ykc
	Name        string `json:"name"`        // 展示名称，如 云快充
	NeedVersion bool   `json:"needVersion"` // 是否需要选择协议版本
}

// protocolInspector 平台协议解析器：解析失败返回 error；用于自动识别时 error 视为不匹配
type protocolInspector struct {
	meta    ProtocolMeta
	inspect func(raw []byte, version string) (InspectResult, error)
}

// protocolInspectors 已注册的平台协议解析器，按注册顺序参与自动识别
var protocolInspectors []protocolInspector

func init() {
	// 内置云快充协议；后续其它平台协议在各自文件 init() 中调用 RegisterProtocol 即可
	RegisterProtocol(
		ProtocolMeta{Code: "ykc", Name: "云快充", NeedVersion: true},
		inspectYkc,
	)
}

// RegisterProtocol 注册平台协议解析器。自动识别按注册顺序依次尝试，先匹配成功者生效。
func RegisterProtocol(meta ProtocolMeta, inspect func(raw []byte, version string) (InspectResult, error)) {
	if meta.Code == "" || inspect == nil {
		return
	}
	protocolInspectors = append(protocolInspectors, protocolInspector{meta: meta, inspect: inspect})
}

// InspectProtocols 返回已注册的平台协议列表（供界面渲染协议选项）
func InspectProtocols() []ProtocolMeta {
	out := make([]ProtocolMeta, 0, len(protocolInspectors))
	for _, p := range protocolInspectors {
		out = append(out, p.meta)
	}
	return out
}

// inspectYkc 云快充协议解析器
func inspectYkc(raw []byte, version string) (InspectResult, error) {
	spec, layout, f, explicit, err := decodeForInspect(raw, version)
	if err != nil {
		return InspectResult{}, err
	}
	return buildYkcInspect(raw, spec, layout, f, explicit), nil
}

// InspectMessage 解析界面输入的十六进制报文。
//
// protocol：空 / auto 自动识别，其余为已注册平台协议标识（如 ykc）；
// version：协议版本（云快充为 V15/V16/V17/V18/V21），空 / auto 时自动识别；
// hexText：十六进制字符串，支持空格、换行、0x 前缀与常见分隔符。
func InspectMessage(protocol, version, hexText string) InspectResult {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto == "" {
		proto = "auto"
	}
	ver := strings.ToUpper(strings.TrimSpace(version))

	res := InspectResult{Protocol: proto}
	raw, err := DecodeHexInput(hexText)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Hex = ToHex(raw)
	res.ByteLen = len(raw)

	// 自动识别：按注册顺序依次尝试，全部不匹配时按原始字节展示
	if proto == "auto" {
		for _, p := range protocolInspectors {
			if out, err := p.inspect(raw, ver); err == nil {
				return out
			}
		}
		out := buildRawInspect(raw)
		out.Notes = append(out.Notes, "未识别为已支持的平台协议报文，已按原始字节展示")
		return out
	}

	for _, p := range protocolInspectors {
		if p.meta.Code != proto {
			continue
		}
		out, err := p.inspect(raw, ver)
		if err != nil {
			res.ProtocolDesc = p.meta.Name
			res.Error = err.Error()
			return res
		}
		return out
	}

	res.Error = "未知或未注册的平台协议: " + protocol
	return res
}

// DecodeHexInput 解析用户粘贴的十六进制文本
func DecodeHexInput(s string) ([]byte, error) {
	s = strings.ReplaceAll(s, "0x", "")
	s = strings.ReplaceAll(s, "0X", "")
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
			sb.WriteRune(r)
		case r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ',' || r == ';' ||
			r == '-' || r == ':' || r == '_' || r == '|':
			// 分隔符直接忽略
		default:
			return nil, fmt.Errorf("报文包含非法字符 %q（仅支持十六进制数字）", r)
		}
	}
	h := sb.String()
	if h == "" {
		return nil, fmt.Errorf("报文不能为空")
	}
	if len(h)%2 != 0 {
		return nil, fmt.Errorf("十六进制字符数必须为偶数，当前 %d 位", len(h))
	}
	return hex.DecodeString(h)
}

// decodeForInspect 按指定版本或自动识别解析报文帧
func decodeForInspect(raw []byte, version string) (spec, layout *Spec, f Frame, explicit bool, err error) {
	if version != "" && version != "AUTO" {
		explicit = true
		spec = GetSpec(VersionCode(version))
		f, n, e := spec.Decode(raw)
		if e == nil && n != len(raw) {
			e = fmt.Errorf("报文含多余字节：帧长 %d 字节，实际 %d 字节", n, len(raw))
		}
		if e == nil {
			return spec, spec, f, true, nil
		}
		// 平台下行帧可能仍按 V1.x 布局发送（1 字节长度、无发送时间域），回退解析
		if spec.LengthFieldLen != 1 {
			if f2, n2, e2 := specV15.Decode(raw); e2 == nil && n2 == len(raw) {
				return spec, &specV15, f2, true, nil
			}
		}
		return nil, nil, Frame{}, true, e
	}

	// 自动识别：优先按 V2.1 布局（2 字节长度域 + 发送时间域）
	if f, n, e := specV21.Decode(raw); e == nil && n == len(raw) {
		return &specV21, &specV21, f, false, nil
	}
	// 再按 V1.x 布局
	f, n, err := specV15.Decode(raw)
	if err != nil {
		return nil, nil, Frame{}, false, err
	}
	if n != len(raw) {
		return nil, nil, Frame{}, false, fmt.Errorf("报文含多余字节：帧长 %d 字节，实际 %d 字节", n, len(raw))
	}
	spec = inferV1xSpec(f)
	return spec, &specV15, f, false, nil
}

// inferV1xSpec 在 V1.5~V1.8 共用帧结构的前提下，按帧类型 / 登录版本字节推断具体版本
func inferV1xSpec(f Frame) *Spec {
	switch f.Cmd {
	case CmdLogin:
		// V1.8 登录帧前 88 字节为随机密钥密文，协议版本在其后 3 字节 BCD（01 08 01）
		if len(f.Body) >= 100 && f.Body[97] == 0x01 && f.Body[98] == 0x08 {
			return &specV18
		}
		switch atByte(f.Body, 9) {
		case 0x0F:
			return &specV15
		case 0x10:
			return &specV16
		case 0x11:
			return &specV17
		}
		return &specV15
	case CmdApplyCharge2, CmdApplyCharge2Ack, CmdRemoteCharge2Ack, CmdRemoteCharge2,
		CmdRemoteParallelAck, CmdRemoteParallel, CmdParallelCharge, CmdParallelChargeAck:
		return &specV18
	case CmdTradeUp2:
		return &specV17
	}
	return &specV15
}

// buildYkcInspect 构造云快充报文的完整解析结果
func buildYkcInspect(raw []byte, spec, layout *Spec, f Frame, explicit bool) InspectResult {
	res := InspectResult{
		OK:           true,
		Protocol:     "ykc",
		ProtocolDesc: "云快充协议",
		Version:      string(spec.Code),
		VersionDesc:  spec.Desc,
		Detected:     !explicit,
		Hex:          ToHex(raw),
		ByteLen:      len(raw),
	}
	if f.Cmd%2 == 1 {
		res.Direction = "上行"
	} else {
		res.Direction = "下行"
	}
	res.Cmd = fmt.Sprintf("0x%02X", f.Cmd)
	res.CmdDesc = CmdDesc(f.Cmd)
	res.Summary = spec.DescribeFrame(f.Cmd, f.Body)

	res.Sections = append(res.Sections, InspectSection{
		Title:  "帧结构",
		Fields: frameHeaderFields(raw, layout, f),
	})

	bodyStart := frameBodyOffset(layout)
	b := &fieldBuilder{base: bodyStart, body: f.Body}
	parseBodyFields(b, spec, f.Cmd)
	fields := b.fields
	if len(fields) == 0 {
		fields = []InspectField{{
			Name:   "消息体",
			Offset: bodyStart,
			Length: len(f.Body),
			Raw:    ToHex(f.Body),
			Value:  fmt.Sprintf("%d 字节", len(f.Body)),
			Desc:   "该帧类型暂未提供逐字段解析，展示原始消息体",
		}}
	}
	if len(f.Body) > 0 || len(fields) > 0 {
		res.Sections = append(res.Sections, InspectSection{Title: "消息体字段", Fields: fields})
	}
	return res
}

// frameBodyOffset 消息体在完整报文中的起始偏移
func frameBodyOffset(layout *Spec) int {
	off := 1 + layout.LengthFieldLen + 2 + 1 + 1
	if layout.SendTimeField {
		off += 7
	}
	return off
}

// frameHeaderFields 帧结构字段（起始符 / 长度 / 序列号 / 发送时间 / 加密 / 帧类型 / 消息体 / CRC）
func frameHeaderFields(raw []byte, layout *Spec, f Frame) []InspectField {
	var fields []InspectField
	add := func(name string, off, n int, value, desc string) {
		seg := at(raw, off, n)
		if seg == nil {
			return
		}
		fields = append(fields, InspectField{
			Name: name, Offset: off, Length: n,
			Raw: ToHex(seg), Value: value, Desc: desc,
		})
	}
	L := layout.LengthFieldLen
	seqOff := 1 + L
	dataLenSeg := at(raw, 1, L)
	dataLen := 0
	if L == 2 && len(dataLenSeg) == 2 {
		dataLen = int(U16BE(dataLenSeg))
	} else if len(dataLenSeg) == 1 {
		dataLen = int(dataLenSeg[0])
	}
	add("起始符", 0, 1, "0x68", "帧起始符，固定 0x68")
	add("数据长度", 1, L, fmt.Sprintf("%d 字节", dataLen), "序列号 + [发送时间] + 加密标志 + 帧类型 + 消息体")
	add("序列号", seqOff, 2, fmt.Sprintf("0x%04X (%d)", f.Seq, f.Seq), "小端字节序")
	off := seqOff + 2
	if layout.SendTimeField {
		t := f.SendTime
		val := "无效时间"
		if !t.IsZero() {
			val = t.Format("2006-01-02 15:04:05")
		}
		add("发送时间", off, 7, val, "CP56Time2a（仅 V2.1 存在）")
		off += 7
	}
	enc := f.Encrypt
	add("加密标志", off, 1, fmt.Sprintf("0x%02X", enc), map[bool]string{true: "不加密", false: "已加密 / 非 0"}[enc == 0])
	off++
	add("帧类型", off, 1, fmt.Sprintf("0x%02X %s", f.Cmd, CmdDesc(f.Cmd)), "命令码")
	off++
	add("消息体", off, len(f.Body), fmt.Sprintf("%d 字节", len(f.Body)), "")
	if len(raw) >= 2 {
		want := U16LE(raw[len(raw)-2:])
		crc := CRC16Modbus(raw[1+layout.LengthFieldLen : len(raw)-2])
		desc := "CRC16-Modbus，校验通过"
		if crc != want {
			desc = fmt.Sprintf("CRC16-Modbus，校验失败（期望 0x%04X，实际 0x%04X）", want, crc)
		}
		add("CRC16", len(raw)-2, 2, fmt.Sprintf("0x%04X", want), desc)
	}
	return fields
}

// buildRawInspect 未识别协议时的原始十六进制视图
func buildRawInspect(raw []byte) InspectResult {
	res := InspectResult{
		OK:           true,
		Protocol:     "raw",
		ProtocolDesc: "未识别协议",
		Hex:          ToHex(raw),
		ByteLen:      len(raw),
	}
	var lines []InspectField
	for i := 0; i < len(raw); i += 16 {
		end := i + 16
		if end > len(raw) {
			end = len(raw)
		}
		seg := raw[i:end]
		var ascii strings.Builder
		for _, c := range seg {
			if c >= 0x20 && c <= 0x7E {
				ascii.WriteByte(c)
			} else {
				ascii.WriteByte('.')
			}
		}
		lines = append(lines, InspectField{
			Name:   fmt.Sprintf("0x%04X", i),
			Offset: i,
			Length: len(seg),
			Raw:    hexBytesSpaced(seg),
			Value:  ascii.String(),
		})
	}
	if len(lines) > 0 {
		res.Sections = append(res.Sections, InspectSection{Title: "原始字节", Fields: lines})
	}
	return res
}

func hexBytesSpaced(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, v := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02X", v)
	}
	return sb.String()
}

// ---------------- 消息体逐字段解析 ----------------

type fieldBuilder struct {
	base   int // 消息体在完整报文中的起始偏移
	body   []byte
	fields []InspectField
}

// text 记录字段：off/n 为消息体内的偏移与长度
func (b *fieldBuilder) text(name string, off, n int, value, desc string) {
	raw := at(b.body, off, n)
	if raw == nil {
		return
	}
	b.fields = append(b.fields, InspectField{
		Name:   name,
		Offset: b.base + off,
		Length: n,
		Raw:    ToHex(raw),
		Value:  value,
		Desc:   desc,
	})
}

func (b *fieldBuilder) u8(name string, off int, desc string) byte {
	v := atByte(b.body, off)
	b.text(name, off, 1, fmt.Sprintf("%d (0x%02X)", v, v), desc)
	return v
}

func (b *fieldBuilder) enum(name string, off int, desc string, names map[byte]string) byte {
	v := atByte(b.body, off)
	val := fmt.Sprintf("%d (0x%02X)", v, v)
	if s, ok := names[v]; ok {
		val = fmt.Sprintf("%s (%d, 0x%02X)", s, v, v)
	}
	b.text(name, off, 1, val, desc)
	return v
}

func (b *fieldBuilder) u16le(name string, off int, desc string) uint16 {
	seg := at(b.body, off, 2)
	if seg == nil {
		return 0
	}
	v := U16LE(seg)
	b.text(name, off, 2, fmt.Sprintf("%d (0x%04X)", v, v), desc)
	return v
}

func (b *fieldBuilder) u16be(name string, off int, desc string) uint16 {
	seg := at(b.body, off, 2)
	if seg == nil {
		return 0
	}
	v := U16BE(seg)
	b.text(name, off, 2, fmt.Sprintf("%d (0x%04X)", v, v), desc)
	return v
}

func (b *fieldBuilder) u32le(name string, off int, desc string) uint32 {
	seg := at(b.body, off, 4)
	if seg == nil {
		return 0
	}
	v := U32LE(seg)
	b.text(name, off, 4, fmt.Sprintf("%d (0x%08X)", v, v), desc)
	return v
}

func (b *fieldBuilder) bcd(name string, off, n int, desc string) string {
	s := BcdDecode(at(b.body, off, n))
	b.text(name, off, n, s, desc)
	return s
}

func (b *fieldBuilder) ascii(name string, off, n int, desc string) string {
	s := trimASCII(at(b.body, off, n))
	b.text(name, off, n, s, desc)
	return s
}

func (b *fieldBuilder) reverseASCII(name string, off, n int, desc string) string {
	s := reverseASCII(at(b.body, off, n))
	b.text(name, off, n, s, desc)
	return s
}

func (b *fieldBuilder) cp56(name string, off int, desc string) {
	seg := at(b.body, off, 7)
	if seg == nil {
		return
	}
	val := ""
	if t, err := DecodeCP56(seg); err == nil {
		val = t.Format("2006-01-02 15:04:05")
	} else {
		val = "无效时间(" + ToHex(seg) + ")"
	}
	b.text(name, off, 7, val, desc)
}

var (
	// 桩类型
	pileTypeNames = map[byte]string{0: "直流", 1: "交流"}
	// 网络类型
	netTypeNames = map[byte]string{0: "SIM", 1: "LAN", 2: "WAN", 3: "其他"}
	// 运营商
	supplierNames = map[byte]string{0: "移动", 2: "电信", 3: "联通", 4: "其他"}
	// 枪状态
	gunStatusNames = map[byte]string{0: "离线", 1: "故障", 2: "空闲", 3: "充电"}
	// 结果（0 成功）
	ackResultNames = map[byte]string{0: "成功", 1: "失败"}
	// 启停结果（1 成功）
	chargeResultNames = map[byte]string{1: "成功"}
	// 启动方式
	startTypeNames = map[byte]string{1: "刷卡", 2: "账号", 3: "VIN"}
	// 是否需要密码
	needPwdNames = map[byte]string{0: "不需要", 1: "需要"}
	// 电池类型
	batteryTypeNames = map[byte]string{0x03: "磷酸铁锂", 0x06: "三元", 0xFF: "其他"}
	// 充电模式
	chargeModeNames  = map[byte]string{0x01: "恒压", 0x02: "恒流"}
	deviceErrorTypes = map[byte]string{0x01: "车", 0x02: "车桩交互", 0x03: "桩/平台", 0x04: "桩", 0x05: "自定义"}
	qrFormatNames    = map[byte]string{0x00: "前缀+桩编号", 0x01: "前缀+桩编号+枪编号"}
	tradeTypeNames   = map[byte]string{1: "app 启动", 2: "卡启动", 4: "离线卡启动", 5: "VIN 启动"}
)

func parseBodyFields(b *fieldBuilder, spec *Spec, cmd byte) {
	switch cmd {
	case CmdLogin:
		loginFields(b, spec)
	case CmdLoginAck:
		b.bcd("桩编号", 0, 7, "")
		b.enum("登录结果", 7, "0 成功 / 1 失败", ackResultNames)
		b.cp56("系统时间", 8, "平台当前时间")
	case CmdHeartbeat, CmdHeartbeatAck:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
		b.enum("枪状态", 8, "0 离线 / 1 故障 / 2 空闲 / 3 充电", gunStatusNames)
	case CmdBillingVerify:
		b.bcd("桩编号", 0, 7, "")
		b.u16be("计费模型编号", 7, "大端")
	case CmdBillingVerifyAck:
		b.bcd("桩编号", 0, 7, "")
		b.u16be("计费模型编号", 7, "大端")
		b.u8("验证结果", 9, "")
	case CmdBillingModel:
		b.bcd("桩编号", 0, 7, "")
		if len(b.body) >= 9 {
			b.u16be("计费模型编号", 7, "大端（V2.1）")
		}
	case CmdBillingModelAck, CmdBillingModelAckDV, CmdBillingSetting, CmdBillingSettingDV:
		billingModelFields(b, spec)
	case CmdReadRealTime:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
	case CmdRealTimeData:
		realTimeFields(b)
	case CmdHandshake:
		handshakeFields(b)
	case CmdParamConfig:
		paramConfigFields(b)
	case CmdChargeFinish:
		chargeFinishFields(b)
	case CmdError:
		b.bcd("交易流水号", 0, 16, "")
		b.bcd("桩编号", 16, 7, "")
		b.u8("枪号", 23, "")
		seg := at(b.body, 24, 8)
		if seg != nil {
			b.text("错误位", 24, 8, ToHex(seg), "8 字节错误位图，全 0 表示正常")
		}
	case CmdBmsStop, CmdMotorStop:
		stopFields(b, cmd)
	case CmdBmsQa:
		bmsQaFields(b)
	case CmdBmsStatus:
		bmsStatusFields(b)
	case CmdApplyCharge, CmdApplyCharge2:
		applyChargeFields(b)
	case CmdApplyChargeAck, CmdApplyCharge2Ack:
		applyChargeAckFields(b)
	case CmdRemoteCharge, CmdRemoteCharge2:
		remoteChargeFields(b, cmd)
	case CmdRemoteChargeAck, CmdRemoteCharge2Ack:
		remoteChargeAckFields(b)
	case CmdRemoteStop:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
	case CmdRemoteStopAck:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
		b.enum("停止结果", 8, "1 成功 / 其它失败", chargeResultNames)
		b.u8("失败原因", 9, "")
	case CmdTradeUp, CmdTradeUp2, CmdTradeDeepValley:
		tradeFields(b, spec, cmd)
	case CmdTradeAck:
		b.bcd("交易流水号", 0, 16, "")
		b.u8("确认结果", 16, "")
	case CmdMotorStart:
		motorStartFields(b)
	case CmdDeviceError, CmdDeviceErrorReset:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
		b.enum("故障类型", 8, "故障归属", deviceErrorTypes)
		b.u16le("故障编码", 9, "")
		b.cp56("故障时间", 11, "CP56Time2a")
	case CmdVinUpload:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
		b.reverseASCII("VIN", 8, 17, "反序上送")
		b.cp56("上报时间", 25, "CP56Time2a")
	case CmdQrPrefix:
		b.bcd("桩编号", 0, 7, "")
		b.enum("二维码格式", 7, "", qrFormatNames)
		n := int(atByte(b.body, 8))
		if n > len(b.body)-9 {
			n = len(b.body) - 9
		}
		b.u8("前缀长度", 8, "字节")
		if n > 0 {
			b.ascii("二维码前缀", 9, n, "")
		}
	case CmdQrSend:
		b.u8("枪号", 0, "")
		if seg := at(b.body, 1, 2); seg != nil {
			n := int(U16LE(seg))
			b.text("二维码长度", 1, 2, fmt.Sprintf("%d 字节", n), "小端")
			if n > 0 && n <= len(b.body)-3 {
				b.ascii("二维码内容", 3, n, "")
			}
		}
	case CmdQrSend2:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
		if seg := at(b.body, 8, 2); seg != nil {
			n := int(U16LE(seg))
			b.text("二维码长度", 8, 2, fmt.Sprintf("%d 字节", n), "小端")
			if n > 0 && n <= len(b.body)-10 {
				b.ascii("二维码内容", 10, n, "")
			}
		}
	case CmdQrSendAck:
		b.bcd("桩编号", 0, 7, "")
		b.u8("枪号", 7, "")
		b.u8("获取结果", 8, "")
	case CmdTimeSync:
		b.bcd("桩编号", 0, 7, "")
		b.cp56("平台时间", 7, "CP56Time2a")
	case CmdTimeSyncAck:
		b.bcd("桩编号", 0, 7, "")
		b.cp56("桩时间", 7, "CP56Time2a")
	}
}

func loginFields(b *fieldBuilder, spec *Spec) {
	off := 0
	if spec.LoginKind >= 1 {
		if seg := at(b.body, 0, 88); seg != nil {
			json := "已携带（88 字节随机密钥密文）"
			if atByte(b.body, 0) == 0 && atByte(b.body, 87) == 0 {
				json = "未携带（全 0）"
			}
			b.text("随机密钥密文", 0, 88, json, "V1.8+ 登录帧前置密文")
		}
		off = 88
	}
	b.bcd("桩编号", off, 7, "14 位 BCD")
	b.enum("桩类型", off+7, "", pileTypeNames)
	b.u8("枪数量", off+8, "")
	verLen := len(spec.ProtocolVersionBytes())
	if seg := at(b.body, off+9, verLen); seg != nil {
		verVal := spec.Desc
		if (spec.Code == V18 || spec.Code == V21) && len(seg) == 3 {
			verVal = fmt.Sprintf("%d.%d.%d", bcdDigit(seg[0]), bcdDigit(seg[1]), bcdDigit(seg[2]))
		}
		b.text("通信协议版本", off+9, verLen, verVal, "版本字节 "+ToHex(seg))
	}
	off += 9 + verLen
	b.ascii("程序版本号", off, 8, "ASCII")
	off += 8
	b.enum("网络类型", off, "", netTypeNames)
	off++
	b.bcd("SIM 卡号", off, 10, "20 位 BCD")
	off += 10
	b.enum("运营商", off, "", supplierNames)
	off++
	if spec.LoginKind >= 1 {
		b.bcd("Token", off, 7, "V1.8+")
		off += 7
	}
	if spec.LoginKind >= 2 {
		b.ascii("手机号", off, 11, "V2.1")
		off += 11
		b.u8("支持网络制式", off, "")
		b.u8("当前网络制式", off+1, "")
		lonSeg := at(b.body, off+2, 4)
		latSeg := at(b.body, off+6, 4)
		if lonSeg != nil && latSeg != nil {
			lon := float64(U32BE(lonSeg))/1_000_000 - 180
			lat := float64(U32BE(latSeg))/1_000_000 - 90
			b.text("经度", off+2, 4, fmt.Sprintf("%.6f", lon), "偏移 +180，6 位小数")
			b.text("纬度", off+6, 4, fmt.Sprintf("%.6f", lat), "偏移 +90，6 位小数")
		}
	}
}

func billingModelFields(b *fieldBuilder, spec *Spec) {
	b.bcd("桩编号", 0, 7, "")
	b.u16be("计费模型编号", 7, "大端")
	off := 9
	variable := spec.VariableRate
	if !variable && len(b.body) >= 10 {
		if n := int(atByte(b.body, off)); n >= 1 && n <= 48 && len(b.body) == off+1+8*n+1+48 {
			variable = true
		}
	}
	count := spec.RateSegment
	if variable {
		count = int(b.u8("费率段数量", off, "可变费率段"))
		off++
	} else {
		count = (len(b.body) - 58) / 8
	}
	if count < 0 {
		count = 0
	}
	if count > 48 {
		count = 48
	}
	ep := make([]float64, count)
	sp := make([]float64, count)
	valid := make([]bool, count)
	for i := 0; i < count; i++ {
		if off+8 > len(b.body) {
			break
		}
		ep[i] = WirePrice(U32LE(at(b.body, off, 4)))
		sp[i] = WirePrice(U32LE(at(b.body, off+4, 4)))
		valid[i] = true
		name := SectionName(i)
		b.text(name+"段电价", off, 4, fmt.Sprintf("%.5f 元/度", ep[i]), "")
		b.text(name+"段服务费", off+4, 4, fmt.Sprintf("%.5f 元/度", sp[i]), "")
		off += 8
	}
	if off < len(b.body) {
		b.u8("计损比例", off, "%")
		off++
	}
	if off+48 <= len(b.body) {
		idx := b.body[off : off+48]
		b.text("费率时段表", off, 48, "48 个半小时时段对应的费率段索引", "每字节 1 个时段，00:00 起每 30 分钟")
		// 将 48 个半小时索引合并为连续时间段（0~24 点），直接展示各时段费率段与合计电价
		start := 0
		for i := 1; i <= 48; i++ {
			if i < 48 && idx[i] == idx[start] {
				continue
			}
			seg := int(idx[start])
			var val string
			if seg >= 0 && seg < count && valid[seg] {
				val = fmt.Sprintf("%s段 %.5f 元/度（电费 %.5f + 服务费 %.5f）",
					SectionName(seg), ep[seg]+sp[seg], ep[seg], sp[seg])
			} else {
				val = fmt.Sprintf("无效费率段索引 %d", seg)
			}
			b.text("时段电价 "+slotClock(start)+"-"+slotClock(i), off+start, i-start, val,
				fmt.Sprintf("费率段索引 %d", seg))
			start = i
		}
	}
}

// slotClock 将半小时时段序号（0~48）映射为 00:00~24:00 时刻
func slotClock(slot int) string {
	if slot < 0 {
		slot = 0
	}
	if slot > 48 {
		slot = 48
	}
	minutes := slot * 30
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func realTimeFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.enum("枪状态", 24, "0 离线 / 1 故障 / 2 空闲 / 3 充电", gunStatusNames)
	b.enum("枪归位状态", 25, "0 未归位 / 1 已归位 / 2 未知", map[byte]string{0: "未归位", 1: "已归位", 2: "未知"})
	b.enum("是否插枪", 26, "0 未插枪 / 1 已插枪", map[byte]string{0: "未插枪", 1: "已插枪"})
	if seg := at(b.body, 27, 2); seg != nil {
		b.text("充电电压", 27, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 29, 2); seg != nil {
		b.text("充电电流", 29, 2, fmt.Sprintf("%.1f A", WireVoltage(U16LE(seg))), "×0.1 A")
	}
	if seg := at(b.body, 31, 1); seg != nil {
		b.text("枪温", 31, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	if seg := at(b.body, 32, 8); seg != nil {
		b.text("枪线编码", 32, 8, fmt.Sprintf("%d", U64LE(seg)), "8 字节小端")
	}
	b.u8("SOC", 40, "%")
	if seg := at(b.body, 41, 1); seg != nil {
		b.text("电池最高温度", 41, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	b.u16le("累计充电时间", 42, "分钟")
	b.u16le("剩余充电时间", 44, "分钟")
	if seg := at(b.body, 46, 4); seg != nil {
		b.text("累计充电电量", 46, 4, fmt.Sprintf("%.4f kWh", WireQuantity(U32LE(seg))), "×0.0001 kWh")
	}
	if seg := at(b.body, 50, 4); seg != nil {
		b.text("计损累计电量", 50, 4, fmt.Sprintf("%.4f kWh", WireQuantity(U32LE(seg))), "×0.0001 kWh")
	}
	if seg := at(b.body, 54, 4); seg != nil {
		b.text("累计充电金额", 54, 4, fmt.Sprintf("%.2f 元", WireQuantity(U32LE(seg))), "×0.0001 元")
	}
	b.u16le("累计故障", 58, "")
	if len(b.body) >= 67 {
		if seg := at(b.body, 60, 1); seg != nil {
			b.text("桩体温度", 60, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "V2.1 扩展，偏移 -50")
		}
		b.u8("烟感", 61, "V2.1 扩展")
		if seg := at(b.body, 62, 5); seg != nil {
			b.text("电表示值", 62, 5, fmt.Sprintf("%.4f kWh", float64(Bin5ToUint64(seg))/10000), "V2.1 扩展，5 字节 BIN，×0.0001")
		}
	}
}

func handshakeFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.bcd("BMS 通信协议版本", 24, 3, "")
	b.enum("电池类型", 27, "", batteryTypeNames)
	if seg := at(b.body, 28, 2); seg != nil {
		b.text("电池额定容量", 28, 2, fmt.Sprintf("%.1f Ah", WireVoltage(U16LE(seg))), "×0.1 Ah")
	}
	if seg := at(b.body, 30, 2); seg != nil {
		b.text("电池额定总电压", 30, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	b.ascii("电池生产厂商", 32, 4, "ASCII")
	if seg := at(b.body, 36, 4); seg != nil {
		b.text("电池组序号", 36, 4, fmt.Sprintf("%d", U32LE(seg)), "")
	}
	if seg := at(b.body, 40, 3); seg != nil {
		b.text("电池生产日期", 40, 3, dateStr(seg), "年(1985 起偏移)-月-日")
	}
	if seg := at(b.body, 43, 3); seg != nil {
		b.text("电池充电次数", 43, 3, fmt.Sprintf("%d", U24LE(seg)), "3 字节小端")
	}
	b.enum("电池产权标识", 46, "", map[byte]string{0: "租赁", 1: "车自有"})
	b.ascii("VIN", 48, 17, "ASCII")
	b.ascii("BMS 软件版本号", 65, 8, "ASCII")
}

func paramConfigFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	if seg := at(b.body, 24, 2); seg != nil {
		b.text("单体最高允许充电电压", 24, 2, fmt.Sprintf("%.2f V", float64(U16LE(seg))/100), "×0.01 V")
	}
	if seg := at(b.body, 26, 2); seg != nil {
		b.text("最高允许充电电流", 26, 2, fmt.Sprintf("%.1f A", WireCurrent(U16LE(seg))), "×0.1 A，偏移 -400")
	}
	if seg := at(b.body, 28, 2); seg != nil {
		b.text("标称总能量", 28, 2, fmt.Sprintf("%.1f kWh", WireVoltage(U16LE(seg))), "×0.1 kWh")
	}
	if seg := at(b.body, 30, 2); seg != nil {
		b.text("最高允许充电总电压", 30, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 32, 1); seg != nil {
		b.text("最高允许温度", 32, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	if seg := at(b.body, 33, 2); seg != nil {
		b.text("当前 SOC", 33, 2, fmt.Sprintf("%.1f %%", float64(U16LE(seg))/10), "×0.1 %")
	}
	if seg := at(b.body, 35, 2); seg != nil {
		b.text("当前电池电压", 35, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 37, 2); seg != nil {
		b.text("桩最高输出电压", 37, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 39, 2); seg != nil {
		b.text("桩最低输出电压", 39, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 41, 2); seg != nil {
		b.text("桩最大输出电流", 41, 2, fmt.Sprintf("%.1f A", WireCurrent(U16LE(seg))), "×0.1 A，偏移 -400")
	}
	if seg := at(b.body, 43, 2); seg != nil {
		b.text("桩最小输出电流", 43, 2, fmt.Sprintf("%.1f A", WireCurrent(U16LE(seg))), "×0.1 A，偏移 -400")
	}
}

func chargeFinishFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.u8("中止 SOC", 24, "%")
	if seg := at(b.body, 25, 2); seg != nil {
		b.text("单体最低电压", 25, 2, fmt.Sprintf("%.2f V", float64(U16LE(seg))/100), "×0.01 V")
	}
	if seg := at(b.body, 27, 2); seg != nil {
		b.text("单体最高电压", 27, 2, fmt.Sprintf("%.2f V", float64(U16LE(seg))/100), "×0.01 V")
	}
	if seg := at(b.body, 29, 1); seg != nil {
		b.text("最低温度", 29, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	if seg := at(b.body, 30, 1); seg != nil {
		b.text("最高温度", 30, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	b.u16le("累计充电时间", 31, "分钟")
	if seg := at(b.body, 33, 2); seg != nil {
		b.text("输出能量", 33, 2, fmt.Sprintf("%.1f kWh", float64(U16LE(seg))/10), "×0.1 kWh")
	}
	b.ascii("充电机编号", 35, 4, "ASCII")
}

func stopFields(b *fieldBuilder, cmd byte) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	reason := atByte(b.body, 24)
	var fields []bitField
	if cmd == CmdBmsStop {
		fields = []bitField{
			{0x03, "达到 SOC 目标值"}, {0x0C, "达到总电压设定值"},
			{0x30, "达到单体电压设定值"}, {0xC0, "充电机主动中止"},
		}
	} else {
		fields = []bitField{
			{0x03, "达到充电机设定条件"}, {0x0C, "人工中止"},
			{0x30, "异常中止"}, {0xC0, "BMS 主动中止"},
		}
	}
	desc := stopBits(reason, fields)
	if desc == "" {
		desc = "无"
	}
	b.text("中止原因", 24, 1, fmt.Sprintf("%s (0x%02X)", desc, reason), "按位解析")
	b.u16le("故障原因", 25, "")
	b.u8("错误原因", 27, "")
}

func bmsQaFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	if seg := at(b.body, 24, 2); seg != nil {
		b.text("BMS 需求电压", 24, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 26, 2); seg != nil {
		b.text("BMS 需求电流", 26, 2, fmt.Sprintf("%.1f A", WireCurrent(U16LE(seg))), "×0.1 A，偏移 -400")
	}
	b.enum("充电模式", 28, "", chargeModeNames)
	if seg := at(b.body, 29, 2); seg != nil {
		b.text("BMS 测量电压", 29, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 31, 2); seg != nil {
		b.text("BMS 测量电流", 31, 2, fmt.Sprintf("%.1f A", WireCurrent(U16LE(seg))), "×0.1 A，偏移 -400")
	}
	if seg := at(b.body, 33, 2); seg != nil {
		v := U16LE(seg)
		b.text("最高单体电压", 33, 2, fmt.Sprintf("%.2f V（第 %d 组）", float64(v&0x0FFF)/100, v>>12), "低 12 位电压 ×0.01V，高 4 位组号")
	}
	b.u8("SOC", 35, "%")
	b.u16le("剩余充电时间", 36, "分钟")
	if seg := at(b.body, 38, 2); seg != nil {
		b.text("桩输出电压", 38, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	if seg := at(b.body, 40, 2); seg != nil {
		b.text("桩输出电流", 40, 2, fmt.Sprintf("%.1f A", WireCurrent(U16LE(seg))), "×0.1 A，偏移 -400")
	}
	b.u16le("累计充电时间", 42, "分钟")
}

func bmsStatusFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	if seg := at(b.body, 24, 1); seg != nil {
		b.text("最高单体电压编号", 24, 1, fmt.Sprintf("%d", int(seg[0])+1), "报文值 +1")
	}
	if seg := at(b.body, 25, 1); seg != nil {
		b.text("最高温度", 25, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	if seg := at(b.body, 26, 1); seg != nil {
		b.text("最高温度点编号", 26, 1, fmt.Sprintf("%d", int(seg[0])+1), "报文值 +1")
	}
	if seg := at(b.body, 27, 1); seg != nil {
		b.text("最低温度", 27, 1, fmt.Sprintf("%d ℃", WireTemp(seg[0])), "偏移 -50")
	}
	if seg := at(b.body, 28, 1); seg != nil {
		b.text("最低温度点编号", 28, 1, fmt.Sprintf("%d", int(seg[0])+1), "报文值 +1")
	}
	b.u8("状态字节 1", 29, "")
	b.u8("状态字节 2", 30, "")
}

func applyChargeFields(b *fieldBuilder) {
	b.bcd("桩编号", 0, 7, "")
	b.u8("枪号", 7, "")
	b.enum("启动方式", 8, "1 刷卡 / 2 账号 / 3 VIN", startTypeNames)
	b.enum("是否需要密码", 9, "", needPwdNames)
	b.ascii("账号或物理卡号", 10, 8, "ASCII")
	pwd := at(b.body, 18, 16)
	if pwd != nil {
		val := trimASCII(pwd)
		if val == "" {
			val = "（空）"
		}
		b.text("输入密码", 18, 16, val, "MD5 16 位小写")
	}
	b.reverseASCII("VIN", 34, 17, "反序上送")
}

func applyChargeAckFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.bcd("逻辑卡号", 24, 8, "")
	if seg := at(b.body, 32, 4); seg != nil {
		b.text("账户余额", 32, 4, fmt.Sprintf("%.2f 元", float64(U32LE(seg))/100), "×0.01 元")
	}
	if len(b.body) >= 40 {
		if seg := at(b.body, 36, 2); seg != nil {
			b.text("最大功率", 36, 2, fmt.Sprintf("%d kW", U16LE(seg)), "V1.8+")
		}
		b.enum("鉴权成功标志", 38, "0 成功 / 其它失败", ackResultNames)
		b.u8("失败原因", 39, "")
	} else if len(b.body) >= 38 {
		b.enum("鉴权成功标志", 36, "0 成功 / 其它失败", ackResultNames)
		b.u8("失败原因", 37, "")
	}
}

func remoteChargeFields(b *fieldBuilder, cmd byte) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.bcd("逻辑卡号", 24, 8, "")
	if seg := at(b.body, 32, 8); seg != nil {
		b.text("物理卡号", 32, 8, fmt.Sprintf("%d", U64LE(seg)), "8 字节小端")
	}
	if seg := at(b.body, 40, 4); seg != nil {
		b.text("账户余额", 40, 4, fmt.Sprintf("%.2f 元", float64(U32LE(seg))/100), "×0.01 元")
	}
	if cmd == CmdRemoteCharge2 {
		if len(b.body) >= 46 {
			if seg := at(b.body, 44, 2); seg != nil {
				b.text("最大功率", 44, 2, fmt.Sprintf("%d kW", U16LE(seg)), "V1.8+")
			}
		}
		if len(b.body) >= 51 {
			b.u8("SOC 限制", 46, "%")
			if seg := at(b.body, 47, 4); seg != nil {
				b.text("电量限制", 47, 4, fmt.Sprintf("%.4f kWh", WireQuantity(U32LE(seg))), "×0.0001 kWh")
			}
		}
	}
}

func remoteChargeAckFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.enum("启动结果", 24, "1 成功 / 其它失败", chargeResultNames)
	b.u8("失败原因", 25, "")
}

func tradeFields(b *fieldBuilder, spec *Spec, cmd byte) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.cp56("充电开始时间", 24, "CP56Time2a")
	b.cp56("充电结束时间", 31, "CP56Time2a")

	isV17Layout := cmd == CmdTradeUp2
	fixedStart := 38
	rateStart := 38
	rateCount := 4
	if isV17Layout {
		b.bcd("电表表号", 38, 6, "V1.7+")
		b.text("电表密文", 44, 34, "（34 字节，未解密）", "V1.7+")
		b.u16le("电表协议版本号", 78, "V1.7+")
		b.u8("加密方式", 80, "V1.7+")
		if spec.Code == V21 {
			// V2.1：固定字段 81~137，尾部为费率数量 + 费率明细 + 48 个半小时时段电量
			fixedStart = 81
			writeTradeFixedFields(b, fixedStart)
			afterCard := fixedStart + 56
			n := int(b.u8("费率时段数量", afterCard, "V2.1"))
			if n > 48 {
				n = 48
			}
			pos := afterCard + 1
			for i := 0; i < n; i++ {
				if pos+16 > len(b.body) {
					break
				}
				rateField(b, SectionName(i), pos)
				pos += 16
			}
			if pos+192 <= len(b.body) {
				parts := make([]string, 48)
				for i := 0; i < 48; i++ {
					parts[i] = fmt.Sprintf("%.4f", WireQuantity(U32LE(at(b.body, pos+i*4, 4))))
				}
				b.text("48 个半小时时段电量", pos, 192, strings.Join(parts, ", ")+" kWh", "每 4 字节 ×0.0001 kWh，00:00 起每 30 分钟")
			}
			return
		}
		// V1.7 / V1.8：固定字段 = 头部 81 + N 个费率块(4 或 5) + 56
		if n := (len(b.body) - 81 - 56) / 16; n >= 1 && n <= 8 {
			rateCount = n
		}
		fixedStart = 81 + rateCount*16
	} else if cmd == CmdTradeDeepValley {
		rateCount = 5
		fixedStart = 38 + rateCount*16
	} else {
		rateCount = 4
		fixedStart = 38 + rateCount*16
	}
	for i := 0; i < rateCount; i++ {
		off := rateStart + i*16
		if off+16 > len(b.body) {
			break
		}
		rateField(b, SectionName(i), off)
	}
	writeTradeFixedFields(b, fixedStart)
}

// tradeFixedOffset 交易记录固定字段（电表起值…卡号）在消息体中的起始偏移
func tradeFixedOffset(spec *Spec, cmd byte, body []byte) int {
	if cmd != CmdTradeUp2 {
		return len(body) - 56
	}
	if spec.Code == V21 {
		return 81
	}
	rateCount := (len(body) - 81 - 56) / 16
	if rateCount < 1 || rateCount > 8 {
		rateCount = 4
	}
	return 81 + rateCount*16
}

// writeTradeFixedFields 记录交易记录尾部固定字段：电表起止、电量、金额、VIN、交易类型、时间、停止原因、卡号
func writeTradeFixedFields(b *fieldBuilder, off int) {
	if off < 0 || off+56 > len(b.body) {
		return
	}
	if seg := at(b.body, off, 5); seg != nil {
		b.text("电表起值", off, 5, fmt.Sprintf("%.4f kWh", float64(Bin5ToUint64(seg))/10000), "5 字节 BIN，×0.0001")
	}
	if seg := at(b.body, off+5, 5); seg != nil {
		b.text("电表止值", off+5, 5, fmt.Sprintf("%.4f kWh", float64(Bin5ToUint64(seg))/10000), "5 字节 BIN，×0.0001")
	}
	if seg := at(b.body, off+10, 4); seg != nil {
		b.text("总电量", off+10, 4, fmt.Sprintf("%.4f kWh", WireQuantity(U32LE(seg))), "×0.0001 kWh")
	}
	if seg := at(b.body, off+14, 4); seg != nil {
		b.text("计损电量", off+14, 4, fmt.Sprintf("%.4f kWh", WireQuantity(U32LE(seg))), "×0.0001 kWh")
	}
	if seg := at(b.body, off+18, 4); seg != nil {
		b.text("总金额", off+18, 4, fmt.Sprintf("%.2f 元", WireQuantity(U32LE(seg))), "×0.0001 元")
	}
	b.ascii("VIN", off+22, 17, "ASCII")
	b.enum("交易类型", off+39, "", tradeTypeNames)
	b.cp56("交易时间", off+40, "CP56Time2a")
	if seg := at(b.body, off+47, 1); seg != nil {
		b.text("停止原因", off+47, 1, fmt.Sprintf("%s (0x%02X)", StopReasonDesc(seg[0]), seg[0]), "")
	}
	if seg := at(b.body, off+48, 8); seg != nil {
		b.text("卡号", off+48, 8, fmt.Sprintf("%d", U64LE(seg)), "8 字节小端")
	}
}

// rateField 记录单个费率明细块：单价 4B + 电量 4B + 计损电量 4B + 金额 4B
func rateField(b *fieldBuilder, name string, off int) {
	if off+16 > len(b.body) {
		return
	}
	parts := []string{
		fmt.Sprintf("单价 %.5f 元/度", WirePrice(U32LE(at(b.body, off, 4)))),
		fmt.Sprintf("电量 %.4f kWh", WireQuantity(U32LE(at(b.body, off+4, 4)))),
		fmt.Sprintf("计损 %.4f kWh", WireQuantity(U32LE(at(b.body, off+8, 4)))),
		fmt.Sprintf("金额 %.2f 元", WireQuantity(U32LE(at(b.body, off+12, 4)))),
	}
	b.text(name+"段明细", off, 16, strings.Join(parts, "，"), "单价 4B + 电量 4B + 计损电量 4B + 金额 4B")
}

func motorStartFields(b *fieldBuilder) {
	b.bcd("交易流水号", 0, 16, "")
	b.bcd("桩编号", 16, 7, "")
	b.u8("枪号", 23, "")
	b.enum("启动结果", 24, "0 成功 / 1 失败", ackResultNames)
	b.u16le("失败原因", 25, "")
	if seg := at(b.body, 27, 5); seg != nil {
		b.text("当前电表总值", 27, 5, fmt.Sprintf("%.4f kWh", float64(Bin5ToUint64(seg))/10000), "5 字节 BIN，×0.0001")
	}
	if seg := at(b.body, 32, 2); seg != nil {
		b.text("额定电压", 32, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	b.bcd("BMS 通信协议版本", 34, 3, "")
	b.enum("电池类型", 37, "", batteryTypeNames)
	if seg := at(b.body, 38, 2); seg != nil {
		b.text("电池额定容量", 38, 2, fmt.Sprintf("%.1f Ah", WireVoltage(U16LE(seg))), "×0.1 Ah")
	}
	if seg := at(b.body, 40, 2); seg != nil {
		b.text("电池额定总电压", 40, 2, fmt.Sprintf("%.1f V", WireVoltage(U16LE(seg))), "×0.1 V")
	}
	b.ascii("电池生产厂商", 42, 4, "ASCII")
	if seg := at(b.body, 46, 4); seg != nil {
		b.text("电池组序号", 46, 4, fmt.Sprintf("%d", U32LE(seg)), "")
	}
	if seg := at(b.body, 50, 3); seg != nil {
		b.text("电池生产日期", 50, 3, dateStr(seg), "年(1985 起偏移)-月-日")
	}
	if seg := at(b.body, 53, 3); seg != nil {
		b.text("电池充电次数", 53, 3, fmt.Sprintf("%d", U24LE(seg)), "3 字节小端")
	}
	b.enum("电池产权标识", 56, "", map[byte]string{0: "租赁", 1: "车自有"})
	b.ascii("VIN", 58, 17, "ASCII")
	b.ascii("BMS 软件版本号", 75, 8, "ASCII")
}

// bcdDigit 单字节 BCD（如 0x18 → 18）
func bcdDigit(v byte) int { return int(v>>4)*10 + int(v&0x0F) }

// U24LE 解析 3 字节小端无符号整数
func U24LE(b []byte) uint32 {
	if len(b) < 3 {
		return 0
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
}

// U32BE 解析 4 字节大端无符号整数
func U32BE(b []byte) uint32 {
	if len(b) < 4 {
		return 0
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}
