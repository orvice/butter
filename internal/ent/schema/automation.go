package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Automation is one workspace's scheduled or manual job definition. The
// version column is the compare-and-swap token every write path shares (Web,
// Flutter, the system agent and the Workspace MCP): a stale writer is refused
// rather than silently overwriting a newer definition.
type Automation struct{ ent.Schema }

func (Automation) Annotations() []schema.Annotation { return table("automations") }

func (Automation) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("name").Immutable().Annotations(byteOrder),
		field.Bool("enabled"),
		field.String("trigger_type").Default(""),
		field.Time("updated_at").Optional().Nillable(),
		// A fresh token on every write; a definition without one is never
		// matched by a conditional update.
		field.String("version").Annotations(byteOrder),
		payload("spec"),
	}
}

func (Automation) Indexes() []ent.Index {
	return []ent.Index{
		// One definition per name in a workspace.
		index.Fields("workspace_id", "name").Unique(),
		index.Fields("workspace_id", "updated_at"),
		index.Fields("workspace_id", "trigger_type"),
	}
}

// AutomationRun is one execution of a definition. finished_at stays null until
// the run ends, which is what keeps the retention cleanup off a run that is
// still RUNNING or WAITING_INPUT.
type AutomationRun struct{ ent.Schema }

func (AutomationRun) Annotations() []schema.Annotation { return table("automation_runs") }

func (AutomationRun) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("automation_name").Immutable().Annotations(byteOrder),
		field.String("status"),
		field.String("trigger_type").Default(""),
		field.Time("started_at"),
		field.Time("finished_at").Optional().Nillable(),
		// The session coordinates a WAITING_INPUT run is resumed by. A runner
		// turn knows only these, never a workspace.
		field.String("session_app_name").Default(""),
		field.String("session_user_id").Default(""),
		field.String("session_id").Default(""),
		payload("spec"),
	}
}

func (AutomationRun) Indexes() []ent.Index {
	return []ent.Index{
		// The listing cursor: (started_at, id) newest first.
		index.Fields("workspace_id", "started_at", "id"),
		index.Fields("workspace_id", "automation_name", "started_at", "id"),
		index.Fields("workspace_id", "status"),
		// Stale-run reconciliation lists RUNNING runs across workspaces.
		index.Fields("status", "started_at"),
		index.Fields("session_app_name", "session_user_id", "session_id", "status"),
		index.Fields("finished_at"), // retention
	}
}

// AutomationStepRun is one step of one run.
type AutomationStepRun struct{ ent.Schema }

func (AutomationStepRun) Annotations() []schema.Annotation { return table("automation_step_runs") }

func (AutomationStepRun) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("run_id").Immutable(),
		field.String("automation_name").Immutable().Annotations(byteOrder),
		field.String("step_name").Default(""),
		field.String("step_type").Default(""),
		field.String("status"),
		field.Int32("order"),
		field.Time("started_at").Optional().Nillable(),
		field.Time("finished_at").Optional().Nillable(),
		payload("spec"),
	}
}

func (AutomationStepRun) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "run_id", "order"),
		index.Fields("workspace_id", "automation_name", "started_at"),
		index.Fields("workspace_id", "status"),
		index.Fields("finished_at"), // retention
	}
}
