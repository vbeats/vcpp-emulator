package emu

import (
	"strings"
	"testing"

	"vcpp-emulator/internal/ykc"
)

// TestNormalizeVin 未填写 VIN 时应回退模拟 VIN，且规范化大小写与长度
func TestNormalizeVin(t *testing.T) {
	if got := normalizeVin(""); got != defaultVin {
		t.Fatalf("空 VIN 应回退默认模拟 VIN，实际 %q", got)
	}
	if got := normalizeVin(" lsvau2180n2183294extra "); got != "LSVAU2180N2183294" {
		t.Fatalf("VIN 应规范化并截断为 17 位大写，实际 %q", got)
	}
	if len(defaultVin) != 17 {
		t.Fatalf("默认 VIN 应为 17 位，实际 %d", len(defaultVin))
	}
}

// TestHandshakeAndTradeVinForward 充电握手与交易记录中的 VIN 应按文档正序 17 字节 ASCII 上送
func TestHandshakeAndTradeVinForward(t *testing.T) {
	s := NewSession("0202612312138455487627137025", ykc.StartTypeCard, "0000000000000000", "",
		ChargeTarget{Mode: "amount", Amount: 30}, 60, 20, 750, 250, 0)
	if s.Vin != defaultVin || s.BMS.Vin != defaultVin {
		t.Fatalf("会话与 BMS 应携带默认模拟 VIN，实际 %q / %q", s.Vin, s.BMS.Vin)
	}

	// 0x15 充电握手：交易流水号 16 + 桩号 7 + 枪号 1 + BMS 头 23 + 产权/预留 2 + VIN 17
	hs := ykc.BuildHandshake(ykc.Handshake{BmsInfo: s.BMS, TradeNo: s.TradeNo, PileNo: "37000100010001", GunNo: 1})
	vinOff := 16 + 7 + 1 + 24
	if got := string(hs[vinOff : vinOff+17]); got != defaultVin {
		t.Fatalf("握手 VIN 应为正序 ASCII %q，实际 %q", defaultVin, got)
	}

	// 0x3B 交易记录：VIN 位于费率 4 段后的总金额之后
	trade := (&ykc.Spec{}).BuildTrade(ykc.TradeRecord{
		TradeNo: s.TradeNo, PileNo: "37000100010001", GunNo: 1,
		Rates: make([]ykc.RateAmount, 4), Vin: s.Vin,
	})
	tradeVinOff := 16 + 7 + 1 + 7 + 7 + 4*16 + 5 + 5 + 4 + 4 + 4
	if got := string(trade[tradeVinOff : tradeVinOff+17]); got != defaultVin {
		t.Fatalf("交易记录 VIN 应为正序 ASCII %q，实际 %q", defaultVin, got)
	}
	if strings.ContainsRune(string(hs), 'ÿ') || strings.ContainsRune(string(trade), 'ÿ') {
		t.Fatal("充电握手 / 交易记录不应输出全 0xFF 的乱码 VIN")
	}
}
