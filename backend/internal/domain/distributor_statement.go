package domain

import "time"

// StatementAdjustment 分销商账单的人工调整项（存于 distributor_statements.adjustments JSONB）。
// 放在 domain 而非 ent/schema：ent 生成代码引用该类型，放 schema 包会与 mixins 产生 import cycle。
type StatementAdjustment struct {
	AmountUSD float64   `json:"amount_usd"`
	Reason    string    `json:"reason"`
	By        int64     `json:"by"`
	At        time.Time `json:"at"`
}
