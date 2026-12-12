//go:build go1.27

package https

import "testing"

func TestMLLeaf(t *testing.T) { testMutualTLS(t, "ml-dsa-65") }
