package sqlstate

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestStatementCancelledFindsOnlyACancelledStatement(t *testing.T) {
	cancelled := &pgconn.PgError{Code: "57014"}
	for _, err := range []error{cancelled, fmt.Errorf("save battle: %w", cancelled), errors.Join(errors.New("other"), cancelled)} {
		if !StatementCancelled(err) {
			t.Errorf("%v is not recognised", err)
		}
	}
	for _, err := range []error{nil, errors.New("57014"), context.Canceled, context.DeadlineExceeded, &pgconn.PgError{Code: "57P01"}} {
		if StatementCancelled(err) {
			t.Errorf("%v counts as a cancelled statement", err)
		}
	}
}
