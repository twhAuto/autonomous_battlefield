// Package sqlstate tells apart the PostgreSQL errors that code above the repositories acts
// on. It links no database code, so HTTP handlers can use it.
package sqlstate

import "errors"

// StatementCancelled reports whether err comes from a statement that PostgreSQL cancelled. The
// time limit of the services' connections does that, and so can an operator. Nothing that the
// statement or its transaction did is kept, so the work can be tried again.
func StatementCancelled(err error) bool {
	var database interface{ SQLState() string }
	return errors.As(err, &database) && database.SQLState() == "57014"
}
