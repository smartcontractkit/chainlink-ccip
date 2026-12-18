package internal

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink-common/pkg/types/ccipocr3"
)

func TestOCR3PluginsToBuild(t *testing.T) {
	t.Run("empty reads commit then exec", func(t *testing.T) {
		require.Equal(t,
			[]ccipocr3.PluginType{ccipocr3.PluginTypeCCIPCommit, ccipocr3.PluginTypeCCIPExec},
			OCR3PluginsToBuild(nil))
	})
	t.Run("a selection reads only those plugins", func(t *testing.T) {
		require.Equal(t,
			[]ccipocr3.PluginType{ccipocr3.PluginTypeCCIPExec},
			OCR3PluginsToBuild([]ccipocr3.PluginType{ccipocr3.PluginTypeCCIPExec}))
	})
}
