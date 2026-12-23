package lx

import (
	"crypto/sha256"
	"strings"
	"testing"
)

func TestEvictLargeProgramCache(t *testing.T) {
	small := "/* small */ var x = 1;"
	large := "/* large */ var y = 1;\n" + strings.Repeat(" ", maxCachedProgramBytes+128)
	if _, err := compileLXProgram("small.js", small); err != nil {
		t.Fatal(err)
	}
	if _, err := compileLXProgram("large.js", large); err != nil {
		t.Fatal(err)
	}
	smallKey := sha256.Sum256([]byte(small))
	largeKey := sha256.Sum256([]byte(large))
	t.Cleanup(func() {
		compiledProgramCache.Delete(smallKey)
		compiledProgramSizes.Delete(smallKey)
		compiledProgramCache.Delete(largeKey)
		compiledProgramSizes.Delete(largeKey)
	})

	EvictLargeProgramCache()

	if _, ok := compiledProgramCache.Load(smallKey); !ok {
		t.Fatal("expected small script program to stay cached")
	}
	if _, ok := compiledProgramCache.Load(largeKey); ok {
		t.Fatal("expected large script program to be evicted")
	}
}
