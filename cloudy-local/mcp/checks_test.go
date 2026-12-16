package main

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

func TestTestResultsRequireAnActualPass(t *testing.T) {
	log, err := os.Create(filepath.Join(t.TempDir(), "go-test.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	_, err = log.WriteString(`compiler message
{"Action":"run","Test":"TestPassed"}
{"Action":"pass","Test":"TestPassed"}
{"Action":"skip","Test":"TestSkipped"}
{"Action":"fail","Test":"TestFailed"}
{"Action":"pass","Test":"TestMissing/subtest"}
{"Action":"pass","Package":"some/package"}
`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := testResults(log, []string{"TestPassed", "TestSkipped", "TestFailed", "TestMissing"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"TestPassed": "pass", "TestSkipped": "skip", "TestFailed": "fail", "TestMissing": "missing",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("testResults = %v, want %v", got, want)
	}
}
