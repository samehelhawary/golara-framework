package inflector

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

func eq(t *testing.T, want, got string) {
	t.Helper()

	if want != got {
		t.Errorf("want %q, got %q", want, got)
	}
}

// Source: SupportPluralizerTest::testBasicSingular
func TestBasicSingular(t *testing.T) {
	eq(t, "child", Singular("children"))
}

// Source: SupportPluralizerTest::testBasicPlural
func TestBasicPlural(t *testing.T) {
	eq(t, "children", Plural("child", 2))
	eq(t, "cod", Plural("cod", 2))
	eq(t, "The words", Plural("The word", 2))
	eq(t, "Bouquetés", Plural("Bouqueté", 2))
}

// Source: SupportPluralizerTest::testCaseSensitiveSingularUsage
func TestCaseSensitiveSingularUsage(t *testing.T) {
	eq(t, "Child", Singular("Children"))
	eq(t, "CHILD", Singular("CHILDREN"))
	eq(t, "Test", Singular("Tests"))
}

// Source: SupportPluralizerTest::testCaseSensitiveSingularPlural
func TestCaseSensitiveSingularPlural(t *testing.T) {
	eq(t, "Children", Plural("Child", 2))
	eq(t, "CHILDREN", Plural("CHILD", 2))
	eq(t, "Tests", Plural("Test", 2))
	eq(t, "children", Plural("cHiLd", 2))
}

// Source: SupportPluralizerTest::testIfEndOfWordPlural
func TestIfEndOfWordPlural(t *testing.T) {
	eq(t, "VortexFields", Plural("VortexField", 2))
	eq(t, "MatrixFields", Plural("MatrixField", 2))
	eq(t, "IndexFields", Plural("IndexField", 2))
	eq(t, "VertexFields", Plural("VertexField", 2))
	eq(t, "RealHumen", Plural("RealHuman", 2))
}

// Source: SupportPluralizerTest::testPluralWithNegativeCount
func TestPluralWithNegativeCount(t *testing.T) {
	eq(t, "test", Plural("test", 1))
	eq(t, "tests", Plural("test", 2))
	eq(t, "test", Plural("test", -1))
	eq(t, "tests", Plural("test", -2))
}

// Source: SupportPluralizerTest::testPluralNotAppliedForStringEndingWithNonAlphanumericCharacter
func TestPluralNotAppliedForNonAlphanumericEnding(t *testing.T) {
	eq(t, "Alien.", Plural("Alien.", 2))
	eq(t, "Alien!", Plural("Alien!", 2))
	eq(t, "Alien ", Plural("Alien ", 2))
	eq(t, "50%", Plural("50%", 2))
	eq(t, "", Plural("", 2))
}

// Source: SupportPluralizerTest::testPluralAppliedForStringEndingWithNumericCharacter
func TestPluralAppliedForNumericEnding(t *testing.T) {
	eq(t, "User1s", Plural("User1", 2))
	eq(t, "User2s", Plural("User2", 2))
	eq(t, "User3s", Plural("User3", 2))
}

// Source: SupportPluralizerTest::testPluralSupportsArrays
func TestPluralZeroCount(t *testing.T) {
	eq(t, "users", Plural("user", 0))
	eq(t, "user", Plural("user", 1))
	eq(t, "users", Plural("user", 2))
}

func TestRules(t *testing.T) {
	plurals := map[string]string{
		"status": "statuses", "quiz": "quizzes", "ox": "oxen", "mouse": "mice",
		"matrix": "matrices", "vertex": "vertices", "box": "boxes", "church": "churches",
		"category": "categories", "query": "queries", "hive": "hives", "wife": "wives",
		"wolf": "wolves", "analysis": "analyses", "datum": "data", "taxon": "taxa",
		"criterion": "criteria", "person": "people", "woman": "women", "foot": "feet",
		"potato": "potatoes", "cactus": "cacti", "bus": "buses", "alias": "aliases",
		"crisis": "crises", "sheep": "sheep", "software": "software", "goose": "geese",
		"Leaf": "Leaves", "post": "posts", "news": "news", "feedback": "feedback",
	}
	for in, want := range plurals {
		eq(t, want, Pluralize(in))
	}

	singulars := map[string]string{
		"statuses": "status", "campus": "campus", "menus": "menu", "quizzes": "quiz",
		"matrices": "matrix", "indices": "index", "oxen": "ox", "aliases": "alias",
		"tomatoes": "tomato", "cacti": "cactus", "faxes": "fax", "theses": "thesis",
		"shoes": "shoe", "heroes": "hero", "houses": "house", "buses": "bus",
		"mice": "mouse", "boxes": "box", "movies": "movie", "series": "series",
		"cities": "city", "wolves": "wolf", "objectives": "objective", "hives": "hive",
		"drives": "drive", "olives": "olive", "knives": "knife", "diagnoses": "diagnosis",
		"taxa": "taxon", "criteria": "criterion", "media": "media", "regatta": "regatta",
		"people": "person", "men": "man", "children": "child", "feet": "foot",
		"plateaus": "plateau", "tights": "tights", "posts": "post", "class": "class",
		"strata": "stratum", "geese": "goose",
	}
	for in, want := range singulars {
		eq(t, want, Singularize(in))
	}

	eq(t, "", Pluralize(""))
}

func TestUncountable(t *testing.T) {
	eq(t, "recommended", Plural("recommended", 2))
	eq(t, "Related", Plural("Related", 2))

	// The uncountable list is process-wide: each run adds its own word.
	word := fmt.Sprintf("golara%d", uncountableRuns.Add(1))
	if Uncountable(word) {
		t.Fatalf("%s must not start uncountable", word)
	}

	AddUncountable(strings.ToUpper(word[:1]) + word[1:])

	if !Uncountable(word) {
		t.Fatalf("%s must be uncountable after AddUncountable", word)
	}

	eq(t, word, Plural(word, 2))
}

var uncountableRuns atomic.Int64

func TestUseLanguage(t *testing.T) {
	if err := UseLanguage("English"); err != nil {
		t.Fatal(err)
	}

	if err := UseLanguage("french"); !errors.Is(err, ErrUnsupportedLanguage) {
		t.Fatalf("want ErrUnsupportedLanguage, got %v", err)
	}
}

func TestMatchCase(t *testing.T) {
	eq(t, "Foo bars", matchCase("foo bars", "Foo Bar"))
	eq(t, "Foo Bars", asciiUcwords("foo bars"))
	eq(t, "fOO", matchCase("fOO", "fOo"))
}

func BenchmarkPlural(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		_ = Plural("ProductCategory", 2)
	}
}

func TestBoundedCache(t *testing.T) {
	var c boundedCache
	for i := range maxCached + 10 {
		c.put(string(rune('a'+i%26))+string(rune(i)), "x")
	}

	if got := c.n.Load(); got > maxCached {
		t.Fatalf("cache grew to %d", got)
	}

	if _, ok := c.get("missing"); ok {
		t.Fatal("unexpected hit")
	}
}
