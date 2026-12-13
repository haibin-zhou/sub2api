package schema

import (
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
	"github.com/Wei-Shaw/sub2api/internal/domain"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// DistributorStatement 分销商月度账单。
type DistributorStatement struct{ ent.Schema }

func (DistributorStatement) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "distributor_statements"}}
}

func (DistributorStatement) Mixin() []ent.Mixin { return []ent.Mixin{mixins.TimeMixin{}} }

func (DistributorStatement) Fields() []ent.Field {
	dec := map[string]string{dialect.Postgres: "decimal(12,2)"}
	return []ent.Field{
		field.Int64("distributor_id"),
		field.String("period").MaxLen(7),
		field.String("settle_date").MaxLen(10),
		field.Int("commission_count").Default(0),
		field.Float("commission_usd").SchemaType(dec).Default(0),
		field.Float("adjustment_usd").SchemaType(dec).Default(0),
		field.Float("total_usd").SchemaType(dec).Default(0),
		field.JSON("adjustments", []domain.StatementAdjustment{}).
			Default([]domain.StatementAdjustment{}).
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}),
		field.String("status").MaxLen(8).Default("unpaid"),
		field.Time("paid_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Int64("paid_by").Optional().Nillable(),
		field.Int64("balance_record_id").Optional().Nillable(),
	}
}

func (DistributorStatement) Indexes() []ent.Index {
	return []ent.Index{index.Fields("distributor_id", "period").Unique()}
}
