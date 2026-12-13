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

// ReferralReward 老用户裂变邀请奖励：一个被邀请人（首单）对应一条。
// 外键仅在 SQL 迁移中声明，不建 ent edge。
type ReferralReward struct{ ent.Schema }

func (ReferralReward) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "referral_rewards"}}
}

func (ReferralReward) Mixin() []ent.Mixin { return []ent.Mixin{mixins.TimeMixin{}} }

func (ReferralReward) Fields() []ent.Field {
	ts := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{
		field.Int64("inviter_id"),
		field.Int64("invitee_id").Unique(),
		field.Int64("order_id").Unique(),
		field.Time("order_completed_at").SchemaType(ts),
		field.Time("eligible_at").SchemaType(ts),
		field.String("status").MaxLen(16).Default("pending"),
		field.String("void_reason").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Int64("coupon_id").Optional().Nillable(),
	}
}

func (ReferralReward) Indexes() []ent.Index {
	return []ent.Index{index.Fields("inviter_id", "status")}
}
