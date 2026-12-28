package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Automation is one automation definition.
type Automation struct{ ent.Schema }

func (Automation) Annotations() []schema.Annotation { return table("automations") }

func (Automation) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable().Annotations(byteOrder),
		field.String("name").Immutable().Annotations(byteOrder),
		// Changes with every write.
		field.String("version"),
		payload("spec"),
	}
}

func (Automation) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "name").Unique()}
}

// AutomationRun is one run of an automation. It outlives its definition.
type AutomationRun struct{ ent.Schema }

func (AutomationRun) Annotations() []schema.Annotation { return table("automation_runs") }

func (AutomationRun) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("automation_name"),
		field.Int32("status"),
		// In whole milliseconds, like the page token that points at it.
		field.Time("started_at"),
		// Null until the run ended.
		field.Time("finished_at").Optional().Nillable(),
		field.String("session_app_name"),
		field.String("session_user_id"),
		field.String("session_id"),
		payload("spec"),
	}
}

func (AutomationRun) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("steps", AutomationStepRun.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (AutomationRun) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "started_at", "id"),
		index.Fields("workspace_id", "automation_name", "started_at", "id"),
		index.Fields("status", "started_at"),
		// Every turn of every session asks whether a run waits for it.
		index.Fields("session_id"),
		index.Fields("finished_at"),
	}
}

// AutomationStepRun is one step of a run.
type AutomationStepRun struct{ ent.Schema }

func (AutomationStepRun) Annotations() []schema.Annotation { return table("automation_step_runs") }

func (AutomationStepRun) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("run_id").Immutable(),
		field.Int32("step_order"),
		field.Time("started_at"),
		payload("spec"),
	}
}

func (AutomationStepRun) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("run", AutomationRun.Type).Ref("steps").
			Field("run_id").Required().Unique().Immutable(),
	}
}

func (AutomationStepRun) Indexes() []ent.Index {
	return []ent.Index{index.Fields("run_id", "step_order")}
}
