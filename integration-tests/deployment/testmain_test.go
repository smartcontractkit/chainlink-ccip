package deployment

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	code := m.Run()
	if solanaProgramsDir != "" {
		_ = os.RemoveAll(solanaProgramsDir)
	}
	os.Exit(code)
}
