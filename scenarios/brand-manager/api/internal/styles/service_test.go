package styles

import (
	"context"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
	"path/filepath"
	"testing"
)

func TestSeedProtectsFamilyEdits(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "styles.db"), Scenario: "brand-manager", MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Primary().ExecContext(ctx, Schema())
	require.NoError(t, err)
	svc := NewService(NewSQLiteStore(db.Primary(), nil))
	require.NoError(t, svc.Seed(ctx))
	st, err := svc.GetStyleByName(ctx, ConstellationMidnight)
	require.NoError(t, err)
	require.Equal(t, 0.86, st.MarkScale)
	require.Len(t, st.Glow, 3)
	st.MarkScale = 0.72
	_, err = svc.UpdateStyle(ctx, st)
	require.NoError(t, err)
	require.NoError(t, svc.Seed(ctx))
	styles, err := svc.ListStyles(ctx)
	require.NoError(t, err)
	require.Len(t, styles, 1)
	require.Equal(t, 0.72, styles[0].MarkScale)
	lines, err := svc.ListProductLines(ctx)
	require.NoError(t, err)
	require.Len(t, lines, 1)
	require.Equal(t, st.ID, lines[0].ContainerStyleID)
	require.Equal(t, []string{"Aquila", "Vega", "Rigel", "Mizar", "Pan", "Messier"}, lines[0].Products)
}
