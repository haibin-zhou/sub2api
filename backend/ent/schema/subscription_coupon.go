package schema

import (
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SubscriptionCoupon 订阅减免券（邀请奖励发放）。
// 外键仅在 SQL 迁移中声明，不建 ent edge。
type SubscriptionCoupon struct{ ent.Schema }

func (SubscriptionCoupon) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "subscription_coupons"}}
}

func (SubscriptionCoupon) Mixin() []ent.Mixin { return []ent.Mixin{mixins.TimeMixin{}} }

func (SubscriptionCoupon) Fields() []ent.Field {
	ts := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{
		field.Int64("user_id"),
		field.String("source").MaxLen(16).Default("referral"),
		field.Int64("source_ref_id").Optional().Nillable(),
		field.Float("face_usd").SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.String("status").MaxLen(16).Default("available"),
		field.Time("expires_at").SchemaType(ts),
		field.Int64("order_id").Optional().Nillable(),
		field.Float("discount_amount").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(12,2)"}),
		field.String("discount_currency").MaxLen(8).Optional().Nillable(),
		field.Time("reserved_at").Optional().Nillable().SchemaType(ts),
		field.Time("used_at").Optional().Nillable().SchemaType(ts),
		field.String("void_reason").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
	}
}

func (SubscriptionCoupon) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "status", "expires_at"),
		index.Fields("order_id"),
	}
}
