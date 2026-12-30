// Package connection holds the rule for who may use a connection to an outside
// service, whatever the service is: a mailbox today, a ticket system next. The
// connection's identity is its resource row and its credentials are the
// application_secret rows of that resource, so neither depends on MCP.
package connection

import "slices"

// Limits says who may use a connection. An empty list does not limit; the
// absence of a spawner or project never matches a list that is not empty.
type Limits struct {
	Spawners []string
	Projects []string
}

// Any reports whether the connection is limited at all.
func (l Limits) Any() bool { return len(l.Spawners) > 0 || len(l.Projects) > 0 }

// AllowsSpawner takes "" for a run whose spawner could not be resolved.
func (l Limits) AllowsSpawner(id string) bool { return allows(l.Spawners, id) }

// AllowsProject takes nil for a task without a project.
func (l Limits) AllowsProject(id *string) bool {
	if id == nil {
		return allows(l.Projects, "")
	}
	return allows(l.Projects, *id)
}

func allows(list []string, id string) bool {
	return len(list) == 0 || (id != "" && slices.Contains(list, id))
}
