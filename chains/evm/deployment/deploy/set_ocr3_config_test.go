package deploy

import (
	"testing"

	"github.com/stretchr/testify/require"

	ccipocr3 "github.com/smartcontractkit/chainlink-common/pkg/types/ccipocr3"
)

func TestSelectedPluginTypes(t *testing.T) {
	t.Run("empty selects every plugin", func(t *testing.T) {
		selected, err := selectedPluginTypes(nil)
		require.NoError(t, err)
		require.Nil(t, selected)
	})
	t.Run("single plugin", func(t *testing.T) {
		selected, err := selectedPluginTypes([]ccipocr3.PluginType{ccipocr3.PluginTypeCCIPExec})
		require.NoError(t, err)
		require.Equal(t, map[ccipocr3.PluginType]struct{}{ccipocr3.PluginTypeCCIPExec: {}}, selected)
	})
	t.Run("duplicate plugin", func(t *testing.T) {
		_, err := selectedPluginTypes([]ccipocr3.PluginType{ccipocr3.PluginTypeCCIPCommit, ccipocr3.PluginTypeCCIPCommit})
		require.ErrorContains(t, err, "duplicate OCR plugin type")
	})
	t.Run("unknown plugin", func(t *testing.T) {
		_, err := selectedPluginTypes([]ccipocr3.PluginType{7})
		require.ErrorContains(t, err, "unsupported OCR plugin type")
	})
}
