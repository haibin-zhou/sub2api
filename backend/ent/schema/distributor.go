package schema

import (
	"time"

	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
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
		field.String("display_name").MaxRuneLen(100).Default(""),
		field.Float("low_amount_usd").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.Float("high_amount_usd").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.String("notes").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Int64("certified_by").Optional().Nillable(),
		field.Time("certified_at").Default(time.Now).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		// active_since 佣金生效起点：认证或从暂停恢复时刷新，之前完成的订单不计佣。
		field.Time("active_since").Default(time.Now).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		// parent_id 非空表示二级分销商，值为其一级分销商的 users.id。
		field.Int64("parent_id").Optional().Nillable(),
		// suspended_by_admin 管理员停用标记：置位时一级分销商不能重新启用该二级。
		field.Bool("suspended_by_admin").Default(false),
		// 续订返佣规则：renewal_mode 为空表示一级跟随全局默认、二级不返。
		field.String("renewal_mode").MaxLen(8).Optional().Nillable(),
		field.Float("renewal_low_usd").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.Float("renewal_high_usd").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(10,2)"}),
		field.Float("renewal_percent").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "decimal(5,2)"}),
		// renewal_since 续订返佣由「不返」变为「返」的时间，之前完成的续订不追溯。
		field.Time("renewal_since").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (Distributor) Indexes() []ent.Index {
	return []ent.Index{index.Fields("parent_id").StorageKey("idx_distributors_parent")}
}
