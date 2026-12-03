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
