package datastore

import (
	"context"
	"errors"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minishd/minnatropolis/datastore/scan2"
)

var (
	ErrNotUnique   = errors.New("not unique")
	ErrFailsCheck  = errors.New("fails check")
	ErrNotFound    = errors.New("not found")
	ErrUnknownFkey = errors.New("foreign-key violation")
)

// Wrapper around [pgxpool.Pool] so we can
// easily swap the pool for a transaction when needed
type pgxPool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)

	scan2.Querier
}

// Database abstraction to decouple
// DB code from rest of app code
type DataStore struct {
	pool pgxPool
}

// Wrapper around [DataStore] for methods
// that should only be called in a transaction
type DataStoreTx struct {
	DataStore
}

func New(pool *pgxpool.Pool) *DataStore {
	return &DataStore{
		pool: pool,
	}
}

func (ds *DataStore) WithTx(f func(dtx *DataStoreTx) error) error {
	ctx := context.Background()

	// Begin transaction
	tx, err := ds.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Make datastore
	dtx := &DataStoreTx{pool: tx}

	// Call procedure
	if err := f(dtx); err != nil {
		return err
	}

	// There was no error,
	// so commit changes
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	// And return....
	return nil
}

// Register types that we will be taking
// from the database
func init() {
	scan2.Register2[SessionToken]()
	scan2.Register2[User]()
	scan2.Register2[Punishment]()
	scan2.Register2[Party]()
	scan2.Register2[NewUser]()
	scan2.Register2[PunishmentUser]()
	scan2.Register2[PunishmentIP]()
}

// Make sure an Exec() call affected exactly
// one row
func mustOneHit(ct pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if ct.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

// Make sure an Exec() call affected at least
// one row
func mustSomeHit(ct pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if ct.RowsAffected() < 1 {
		return ErrNotFound
	}
	return nil
}

// Convert Postgres error to one we defined
// so other code doesn't deal with [pgx]
func checkPgError(err error) error {
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pe.Code {
		case pgerrcode.UniqueViolation:
			return ErrNotUnique
		case pgerrcode.CheckViolation:
			return ErrFailsCheck
		case pgerrcode.ForeignKeyViolation:
			return ErrUnknownFkey
		}
	}
	return nil
}

// Helper function for our custom types' scanners
func scanStringType[T ~string](src any) T {
	switch s := src.(type) {
	case string:
		return T(s)
	case []byte:
		return T(s)
	default:
		panic("unsupported scan type")
	}
}

// Shared sort-direction type for search queries
type SortDirection int

const (
	SortAscending = iota
	SortDescending
)

func (sd SortDirection) SQL() string {
	switch sd {
	case SortAscending:
		return "ASC"
	case SortDescending:
		return "DESC"
	default:
		panic("invalid sort direction into sql")
	}
}
