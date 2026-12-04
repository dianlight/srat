package migrations

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestSubfolderMigrationAgainstRealSQLite complements the sqlmock tests with
// a real schema: the up migration is idempotent, preserves existing shares by
// defaulting them to the volume root, and the down migration is idempotent.
func TestSubfolderMigrationAgainstRealSQLite(t *testing.T) {
	gormDB, err := gorm.Open(sqlite.Open("file:subfolder00020?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	db, err := gormDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.Exec(`CREATE TABLE exported_shares (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO exported_shares (name) VALUES ('alpha'), ('beta')`)
	require.NoError(t, err)

	ctx := context.Background()
	require.NoError(t, Up00020(ctx, db))
	require.NoError(t, Up00020(ctx, db), "up is idempotent (AutoMigrate may have added the column)")

	has, err := exportedSharesHasSubfolder(ctx, db)
	require.NoError(t, err)
	require.True(t, has)

	type shareRow struct{ name, subfolder string }
	rows, err := db.Query(`SELECT name, subfolder FROM exported_shares ORDER BY name`)
	require.NoError(t, err)
	var got []shareRow
	for rows.Next() {
		var row shareRow
		require.NoError(t, rows.Scan(&row.name, &row.subfolder))
		got = append(got, row)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	assert.Equal(t, []shareRow{{"alpha", ""}, {"beta", ""}}, got,
		"existing shares keep exposing the volume root")

	_, err = db.Exec(`UPDATE exported_shares SET subfolder = 'photos' WHERE name = 'alpha'`)
	require.NoError(t, err)

	require.NoError(t, Down00020(ctx, db))
	require.NoError(t, Down00020(ctx, db), "down is idempotent")
	has, err = exportedSharesHasSubfolder(ctx, db)
	require.NoError(t, err)
	assert.False(t, has)
}
