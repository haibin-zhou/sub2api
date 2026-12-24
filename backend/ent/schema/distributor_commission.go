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

// DistributorCommission 分销佣金明细：首单每个被邀请人每种角色一条，续订每单每种角色一条。
// direct 为直接邀请人；parent 为二级分销时一级分得的部分。
// 外键仅在 SQL 迁移中声明，不建 ent edge。
type DistributorCommission struct{ ent.Schema }

func (DistributorCommission) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "distributor_commissions"}}
}

func (DistributorCommission) Mixin() []ent.Mixin { return []ent.Mixin{mixins.TimeMixin{}} }

func (DistributorCommission) Fields() []ent.Field {
	ts := map[string]string{dialect.Postgres: "timestamptz"}
	return []ent.Field{
		field.Int64("distributor_id"),
		field.Int64("invitee_user_id"),
		field.Int64("order_id"),
		field.Int64("plan_id").Optional().Nillable(),
		field.String("tier").MaxLen(8),
		field.Float("amount_usd").SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.Time("order_completed_at").SchemaType(ts),
		field.Time("eligible_at").SchemaType(ts),
		field.String("status").MaxLen(16).Default("pending"),
		field.String("void_reason").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Int64("statement_id").Optional().Nillable(),
		field.String("role").MaxLen(8).Default("direct"),
		// kind: first 首单；renewal 续订。
		field.String("kind").MaxLen(8).Default("first"),
		// source_distributor_id 仅 parent 行填写：产生该分成的二级分销商。
		field.Int64("source_distributor_id").Optional().Nillable(),
	}
}

func (DistributorCommission) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("distributor_id", "status"),
		index.Fields("invitee_user_id", "role").Unique().StorageKey("uq_distributor_commissions_invitee_role_first").
			Annotations(entsql.IndexWhere("kind = 'first'")),
		index.Fields("order_id", "role").Unique().StorageKey("uq_distributor_commissions_order_role"),
	}
}
