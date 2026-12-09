package strata

import "testing"

func TestEquivalentNamedTypes(t *testing.T) {
	type status int
	type tags []byte
	if !equivalent(status(2), status(2)) || equivalent(status(2), status(3)) {
		t.Error("named comparable types")
	}
	if equivalent(tags("a"), tags("a")) {
		t.Error("uncomparable named slices count as changed")
	}
}
