package pool

import (
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)


// TestNoteModelCostZeroTokensStillDeducts 无 token 口径的计费（3D 按次）仍须扣余额。
//
// 2026-12-03 业务逻辑审查 H-6：NoteModelCost 早先 `tokens <= 0` 直接 return，
// 而 3D 生成按次计费、tokens 恒 0 —— 扣费既不入成本台账也不扣余额，余额内插
// 永不收敛（选号权重虚高、积分保底判据失灵）。
func TestNoteModelCostZeroTokensStillDeducts(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	p.SetCredits("u1", 1000, 0)

	p.NoteModelCost("u1", "hy-3d", 12.5, 0) // 按次计费：无 token

	st, _ := p.Status("u1")
	if got := st.Credits; got != 988 {
		t.Fatalf("3D 扣费未生效：credits=%d want 988（1000-12.5 按整数口径向下取）", got)
	}
	// 单价折算无意义（无 token 口径），但成本条目存在且 credit 被验证过。
	var found bool
	for _, mc := range st.ModelCosts {
		if mc.Model == "hy-3d" {
			found = true
			if mc.CostPer1k != 0 {
				t.Errorf("无 token 口径时 CostPer1k 应为 0，得到 %v", mc.CostPer1k)
			}
		}
	}
	if !found {
		t.Fatalf("3D 成本条目缺失：%+v", st.ModelCosts)
	}

	// 负数 token 仍是非法值，必须拒绝（与 NaN/Inf 同待遇）。
	before, _ := p.Status("u1")
	p.NoteModelCost("u1", "hy-3d", 99, -1)
	after, _ := p.Status("u1")
	if before.Credits != after.Credits {
		t.Fatalf("负数 token 不该扣费：%d -> %d", before.Credits, after.Credits)
	}
}

// TestNoteModelCostRejectsAbnormalCredit 单次 credit 超过上限（5000）视为脏值，整条不记：
// 既不扣余额，也不污染成本账本与每日预算（hub #158 的异常值保护对照）。
func TestNoteModelCostRejectsAbnormalCredit(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	p.SetCredits("u1", 1000, 0)

	p.NoteModelCost("u1", "glm-5.2", 999999, 1000) // 明显异常：整条忽略
	st, _ := p.Status("u1")
	if st.Credits != 1000 {
		t.Fatalf("异常 credit 不该扣余额：credits=%d want 1000", st.Credits)
	}
	if len(st.ModelCosts) != 0 {
		t.Fatalf("异常 credit 不该污染成本账本：%+v", st.ModelCosts)
	}
	// 正常值仍照常扣减（上限只拦明显异常）。
	p.NoteModelCost("u1", "glm-5.2", 12, 1000)
	st, _ = p.Status("u1")
	if st.Credits != 988 {
		t.Fatalf("正常 credit 应扣减：credits=%d want 988", st.Credits)
	}
}
