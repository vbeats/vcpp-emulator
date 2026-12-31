// Package emu 实现云快充充电桩设备模拟器：
// 单桩单 TCP 连接、多枪独立状态机，完整模拟登录/心跳/计费模型/启停/实时数据/交易记录流程。
package emu

import (
	"fmt"
	"time"

	"vcpp-emulator/internal/ykc"
)

// 桩连接状态
const (
	StatusOffline    = "offline"    // 未连接
	StatusConnecting = "connecting" // 连接中
	StatusOnline     = "online"     // 已登录在线
	StatusError      = "error"      // 异常
)

// 枪状态
const (
	GunIdle     = "idle"     // 空闲
	GunPlugged  = "plugged"  // 已插枪
	GunStarting = "starting" // 启动中（等待平台确认）
	GunCharging = "charging" // 充电中
	GunStopping = "stopping" // 停止中（等待交易记录确认）
	GunFault    = "fault"    // 故障
)

// 充电目标模式
const (
	TargetAmount = "amount" // 按金额
	TargetTime   = "time"   // 按时长
	TargetEnergy = "energy" // 按电量
	TargetSoc    = "soc"    // 按 SOC
)

// ChargeTarget 充电目标
type ChargeTarget struct {
	Mode   string  `json:"mode"`
	Amount float64 `json:"amount"` // 元
	Minute float64 `json:"minute"` // 分钟
	Energy float64 `json:"energy"` // kWh
	Soc    int     `json:"soc"`    // %
}

// GunView 前端展示用枪状态
type GunView struct {
	No            int          `json:"no"`
	Status        string       `json:"status"`
	StatusCode    byte         `json:"statusCode"`
	Plugged       bool         `json:"plugged"`
	Voltage       float64      `json:"voltage"`
	Current       float64      `json:"current"`
	Power         float64      `json:"power"`
	Soc           int          `json:"soc"`
	Energy        float64      `json:"energy"`
	Amount        float64      `json:"amount"`
	Minutes       int          `json:"minutes"`
	RemainMinutes int          `json:"remainMinutes"`
	GunTemp       int          `json:"gunTemp"`
	BatteryTemp   int          `json:"batteryTemp"`
	TradeNo       string       `json:"tradeNo"`
	StartType     string       `json:"startType"`
	CardNo        string       `json:"cardNo"`
	Vin           string       `json:"vin"`
	Balance       float64      `json:"balance"`
	Progress      float64      `json:"progress"` // 0~1
	Target        ChargeTarget `json:"target"`
	StopReason    string       `json:"stopReason"`
	WaitSeconds   int          `json:"waitSeconds"` // 等待平台确认剩余秒数
	MaxVolts      float64      `json:"maxVolts"`    // 电池最高允许电压
	MaxAmps       float64      `json:"maxAmps"`     // 电池最高允许电流
	QrCode        string       `json:"qrCode"`      // 本枪二维码内容（前缀+枪号），未下发时为空
}

// BillingSectionView 费率段展示（电费 + 服务费）
type BillingSectionView struct {
	Index int     `json:"index"` // 费率段索引
	Name  string  `json:"name"`  // 尖/峰/平/谷/深谷
	Ep    float64 `json:"ep"`    // 电费率 元/度
	Sp    float64 `json:"sp"`    // 服务费率 元/度
	Price float64 `json:"price"` // 合计单价 元/度
}

// BillingSlotView 半小时时段价格
type BillingSlotView struct {
	Index   int     `json:"index"`   // 0~47（每半小时一段）
	Start   string  `json:"start"`   // 开始时间 HH:MM
	End     string  `json:"end"`     // 结束时间 HH:MM
	Section int     `json:"section"` // 费率段索引
	Name    string  `json:"name"`    // 尖/峰/平/谷/深谷
	Ep      float64 `json:"ep"`      // 电费率
	Sp      float64 `json:"sp"`      // 服务费率
	Price   float64 `json:"price"`   // 合计单价 元/度
}

// BillingView 当前下发给桩的计费模型（含全天 48 时段价格）
type BillingView struct {
	ModelNo      uint16               `json:"modelNo"`      // 计费模型编号
	LossRatio    byte                 `json:"lossRatio"`    // 计损比例 %
	Sections     []BillingSectionView `json:"sections"`     // 费率段
	Slots        []BillingSlotView    `json:"slots"`        // 全天 48 个半小时时段
	CurrentSlot  int                  `json:"currentSlot"`  // 当前时段索引 0~47
	CurrentPrice float64              `json:"currentPrice"` // 当前时段单价 元/度
	CurrentName  string               `json:"currentName"`  // 当前时段费率段名称
	CurrentRange string               `json:"currentRange"` // 当前时段起止 HH:MM-HH:MM
}

// BuildBillingView 把计费模型转为前端展示结构，按 now 计算当前时段
func BuildBillingView(m *ykc.BillingModel, now time.Time) *BillingView {
	if m == nil || len(m.Sections) == 0 {
		return nil
	}
	v := &BillingView{
		ModelNo:   m.ModelNo,
		LossRatio: m.LossRatio,
		Sections:  make([]BillingSectionView, 0, len(m.Sections)),
		Slots:     make([]BillingSlotView, 48),
	}
	for i, s := range m.Sections {
		v.Sections = append(v.Sections, BillingSectionView{
			Index: i, Name: ykc.SectionName(i), Ep: s.Ep, Sp: s.Sp, Price: s.Price(),
		})
	}
	for i := 0; i < 48; i++ {
		seg := 0
		if i < len(m.RateIndex) {
			seg = int(m.RateIndex[i])
		}
		if seg < 0 || seg >= len(m.Sections) {
			seg = 0
		}
		s := m.Sections[seg]
		v.Slots[i] = BillingSlotView{
			Index:   i,
			Start:   slotTime(i),
			End:     slotTime(i + 1),
			Section: seg,
			Name:    ykc.SectionName(seg),
			Ep:      s.Ep,
			Sp:      s.Sp,
			Price:   s.Price(),
		}
	}
	cur := now.Hour()*2 + now.Minute()/30
	if cur < 0 || cur >= len(v.Slots) {
		cur = 0
	}
	slot := v.Slots[cur]
	v.CurrentSlot = cur
	v.CurrentPrice = slot.Price
	v.CurrentName = slot.Name
	v.CurrentRange = slot.Start + "-" + slot.End
	return v
}

// slotTime 半小时时段边界，48 -> 24:00
func slotTime(i int) string {
	return fmt.Sprintf("%02d:%02d", i/2, (i%2)*30)
}

// PileView 前端展示用桩状态
type PileView struct {
	ID           string       `json:"id"`
	PileNo       string       `json:"pileNo"`
	Version      string       `json:"version"`
	VersionDesc  string       `json:"versionDesc"`
	Addr         string       `json:"addr"`
	Status       string       `json:"status"`
	GunCount     int          `json:"gunCount"`
	PileType     string       `json:"pileType"`
	RatedPower   float64      `json:"ratedPower"`
	ProgramVer   string       `json:"programVer"`
	Enabled      bool         `json:"enabled"`
	LoggedIn     bool         `json:"loggedIn"`
	LastError    string       `json:"lastError"`
	SentFrames   int64        `json:"sentFrames"`
	RecvFrames   int64        `json:"recvFrames"`
	Billing      string       `json:"billing"`
	BillingModel *BillingView `json:"billingModel"` // 当前下发的计费模型（含全天 48 时段价格）
	ConnectedAt  string       `json:"connectedAt"`
	QrPrefix     string       `json:"qrPrefix"` // 平台下发的二维码前缀（不含枪号），未下发时为空
	Guns         []GunView    `json:"guns"`
}

// StartRequest 启动充电请求
type StartRequest struct {
	PileID     string       `json:"pileId"`
	GunNo      int          `json:"gunNo"`
	StartType  byte         `json:"startType"` // 1 刷卡 3 VIN
	CardNo     string       `json:"cardNo"`
	Vin        string       `json:"vin"`
	Target     ChargeTarget `json:"target"`
	BatteryKwh float64      `json:"batteryKwh"`
	StartSoc   int          `json:"startSoc"`
	MaxVoltage float64      `json:"maxVoltage"`
	MaxCurrent float64      `json:"maxCurrent"`
}
