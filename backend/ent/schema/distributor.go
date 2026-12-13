package schema

import (
	"time"

	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// Distributor 认证渠道分销商；ID 即 users.id。
type Distributor struct{ ent.Schema }

func (Distributor) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "distributors"}}
}

func (Distributor) Mixin() []ent.Mixin { return []ent.Mixin{mixins.TimeMixin{}} }

func (Distributor) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").Immutable(),
		field.String("status").MaxLen(16).Default("active"),
		field.String("kind").MaxLen(16).Default("other"),
		field.String("display_name").MaxLen(100).Default(""),
		field.Float("low_amount_usd").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.Float("high_amount_usd").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.String("notes").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Int64("certified_by").Optional().Nillable(),
		field.Time("certified_at").Default(time.Now).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		// active_since 佣金生效起点：认证或从暂停恢复时刷新，之前完成的订单不计佣。
		field.Time("active_since").Default(time.Now).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
