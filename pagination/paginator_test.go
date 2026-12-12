package pagination

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func items(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "item" + string(rune('1'+i%9))
	}
	return out
}

func eq[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// --- LengthAwarePaginatorTest ----------------------------------------------

func lap() *LengthAware[string] {
	return NewLengthAware(context.Background(), []string{"item1", "item2", "item3", "item4"}, 4, 2, 2, Options{OnEachSide: 5})
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorGetAndSetPageName
func TestLengthAwarePageName(t *testing.T) {
	p := lap()
	eq(t, "page name", p.PageName(), "page")
	p.SetPageName("p")
	eq(t, "page name", p.PageName(), "p")
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorCanGiveMeRelevantPageInformation
func TestLengthAwarePageInformation(t *testing.T) {
	p := lap()
	eq(t, "last", p.LastPage(), 2)
	eq(t, "current", p.CurrentPage(), 2)
	eq(t, "has pages", p.HasPages(), true)
	eq(t, "has more", p.HasMorePages(), false)
	if !slices.Equal(p.Items(), []string{"item1", "item2", "item3", "item4"}) {
		t.Errorf("items = %v", p.Items())
	}
	eq(t, "on each side", p.OnEachSideCount(), 5)
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorSetCorrectInformationWithNoItems
func TestLengthAwareNoItems(t *testing.T) {
	p := NewLengthAware(context.Background(), []string{}, 0, 2, 1)
	eq(t, "last", p.LastPage(), 1)
	eq(t, "current", p.CurrentPage(), 1)
	eq(t, "has pages", p.HasPages(), false)
	eq(t, "has more", p.HasMorePages(), false)
	eq(t, "empty", p.IsEmpty(), true)
	eq(t, "first item", p.FirstItem(), 0)
	eq(t, "last item", p.LastItem(), 0)
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorDoesNotDivideByZeroWhenPerPageIsZero
func TestLengthAwarePerPageZero(t *testing.T) {
	p := NewLengthAware(context.Background(), []string{"item1", "item2", "item3", "item4"}, 4, 0, 1)
	eq(t, "last", p.LastPage(), 4)
	eq(t, "per page", p.PerPage(), 0)
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorOnFirstAndLastPage
func TestLengthAwareFirstAndLastPage(t *testing.T) {
	p := NewLengthAware(context.Background(), []string{"1", "2", "3", "4"}, 4, 2, 2)
	eq(t, "on last", p.OnLastPage(), true)
	eq(t, "on first", p.OnFirstPage(), false)
	p = NewLengthAware(context.Background(), []string{"1", "2", "3", "4"}, 4, 2, 1)
	eq(t, "on last", p.OnLastPage(), false)
	eq(t, "on first", p.OnFirstPage(), true)
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorCanGenerateUrls,
// testLengthAwarePaginatorCanGenerateUrlsWithoutTrailingSlashes
func TestLengthAwareURLs(t *testing.T) {
	for _, base := range []string{"http://website.com", "http://website.com/test"} {
		p := lap().WithPath(base).SetPageName("foo")
		eq(t, "path", p.Path(), base)
		eq(t, "url", p.URL(p.CurrentPage()), base+"?foo=2")
		eq(t, "url-1", p.URL(p.CurrentPage()-1), base+"?foo=1")
		eq(t, "url-2", p.URL(p.CurrentPage()-2), base+"?foo=1")
	}
}

// Source: LengthAwarePaginatorTest::testLengthAwarePaginatorCanGenerateUrlsWithQuery,
// testLengthAwarePaginatorCorrectlyGenerateUrlsWithQueryAndSpaces
func TestLengthAwareURLsWithQuery(t *testing.T) {
	p := lap().WithPath("http://website.com?sort_by=date").SetPageName("foo")
	eq(t, "url", p.URL(p.CurrentPage()), "http://website.com?sort_by=date&foo=2")
	p = lap().WithPath("http://website.com?key=value%20with%20spaces").SetPageName("foo")
	eq(t, "url", p.URL(p.CurrentPage()), "http://website.com?key=value%20with%20spaces&foo=2")
}

// Source: LengthAwarePaginatorTest::testItRetrievesThePaginatorOptions
func TestLengthAwareOptions(t *testing.T) {
	eq(t, "on each side", lap().Options().OnEachSide, 5)
}

func TestLengthAwareAppendsAndFragment(t *testing.T) {
	p := NewLengthAware(context.Background(), items(3), 30, 3, 2, Options{Path: "/users/", Query: []Param{{"q", "a b"}}})
	p.Appends("sort", "name").Appends("page", 9).Appends("tags", []string{"x", "y"}).WithFragment("list")
	eq(t, "path", p.Path(), "/users")
	eq(t, "url", p.URL(3), "/users?q=a%20b&sort=name&tags%5B0%5D=x&tags%5B1%5D=y&page=3#list")
	eq(t, "fragment", p.Fragment(), "list")
	p.Appends("sort", "email").AppendsAll([]Param{{"flag", true}, {"off", false}, {"none", nil}})
	eq(t, "url", p.URL(1), "/users?q=a%20b&sort=email&tags%5B0%5D=x&tags%5B1%5D=y&flag=1&off=0&page=1#list")
	if len(p.Query()) != 6 {
		t.Errorf("query = %v", p.Query())
	}
}

// --- JSON ---------------------------------------------------------------------

func TestLengthAwareJSON(t *testing.T) {
	p := NewLengthAware(context.Background(), []map[string]any{{"id": 3}, {"id": 4}}, 5, 2, 2, Options{Path: "http://x.test/users"})
	want := `{"current_page":2,"data":[{"id":3},{"id":4}],"first_page_url":"http://x.test/users?page=1","from":3,"last_page":3,` +
		`"last_page_url":"http://x.test/users?page=3","links":[` +
		`{"url":"http://x.test/users?page=1","label":"&laquo; Previous","page":1,"active":false},` +
		`{"url":"http://x.test/users?page=1","label":"1","page":1,"active":false},` +
		`{"url":"http://x.test/users?page=2","label":"2","page":2,"active":true},` +
		`{"url":"http://x.test/users?page=3","label":"3","page":3,"active":false},` +
		`{"url":"http://x.test/users?page=3","label":"Next &raquo;","page":3,"active":false}],` +
		`"next_page_url":"http://x.test/users?page=3","path":"http://x.test/users","per_page":2,` +
		`"prev_page_url":"http://x.test/users?page=1","to":4,"total":5}`
	eq(t, "json", jsonOf(t, p), want)

	empty := NewLengthAware[int](context.Background(), nil, 0, 15, 1)
	eq(t, "empty json", jsonOf(t, empty), `{"current_page":1,"data":[],"first_page_url":"/?page=1","from":null,"last_page":1,`+
		`"last_page_url":"/?page=1","links":[{"url":null,"label":"&laquo; Previous","page":null,"active":false},`+
		`{"url":"/?page=1","label":"1","page":1,"active":true},{"url":null,"label":"Next &raquo;","page":null,"active":false}],`+
		`"next_page_url":null,"path":"/","per_page":15,"prev_page_url":null,"to":null,"total":0}`)
}

func TestLinkCollectionWithSeparators(t *testing.T) {
	p := NewLengthAware(context.Background(), items(1), 20, 1, 10)
	var labels []string
	for _, l := range p.LinkCollection() {
		labels = append(labels, l.Label)
	}
	eq(t, "labels", strings.Join(labels, ","), "&laquo; Previous,1,2,...,7,8,9,10,11,12,13,...,19,20,Next &raquo;")
	data := jsonOf(t, p.LinkCollection()[3])
	eq(t, "separator", data, `{"url":null,"label":"...","active":false}`)
}

// --- PaginatorTest --------------------------------------------------------------

// Source: PaginatorTest::testSimplePaginatorReturnsRelevantContextInformation
func TestSimpleContextInformation(t *testing.T) {
	p := NewSimple(context.Background(), []string{"item3", "item4", "item5"}, 2, 2)
	eq(t, "current", p.CurrentPage(), 2)
	eq(t, "has pages", p.HasPages(), true)
	eq(t, "has more", p.HasMorePages(), true)
	if !slices.Equal(p.Items(), []string{"item3", "item4"}) {
		t.Errorf("items = %v", p.Items())
	}
	eq(t, "json", jsonOf(t, p), `{"current_page":2,"current_page_url":"/?page=2","data":["item3","item4"],"first_page_url":"/?page=1",`+
		`"from":3,"next_page_url":"/?page=3","path":"/","per_page":2,"prev_page_url":"/?page=1","to":4}`)
}

// Source: PaginatorTest::testPaginatorRemovesTrailingSlashes,
// testPaginatorGeneratesUrlsWithoutTrailingSlash, testPaginatorReturnsPath,
// testItRetrievesThePaginatorOptions
func TestSimpleTrailingSlash(t *testing.T) {
	for _, path := range []string{"http://website.com/test/", "http://website.com/test"} {
		p := NewSimple(context.Background(), []string{"item1", "item2", "item3"}, 2, 2, Options{Path: path})
		eq(t, "prev", p.PreviousPageURL(), "http://website.com/test?page=1")
		eq(t, "path", p.Path(), "http://website.com/test")
		eq(t, "options", p.Options().Path, path)
	}
}

// Source: PaginatorTest::testCanTransformPaginatorItems
func TestSimpleThrough(t *testing.T) {
	p := NewSimple(context.Background(), []string{"item1", "item2", "item3"}, 3, 1, Options{Path: "http://website.com/test"})
	p.Through(func(s string) string { return s[4:5] })
	if !slices.Equal(p.Items(), []string{"1", "2", "3"}) {
		t.Errorf("items = %v", p.Items())
	}
	n := MapSimple(p, func(s string) int { return len(s) })
	eq(t, "mapped", jsonOf(t, n.Items()), "[1,1,1]")
	eq(t, "mapped page", n.CurrentPage(), 1)
}

// Source: PaginatorTest::testPaginatorToJson
func TestSimpleToJSON(t *testing.T) {
	p := NewSimple(context.Background(), []string{"item/1", "item2", "item3"}, 3, 1)
	got := jsonOf(t, p)
	var m map[string]any
	if err := json.Unmarshal([]byte(got), &m); err != nil {
		t.Fatal(err)
	}
	if m["next_page_url"] != nil || m["prev_page_url"] != nil || m["from"] != 1.0 || m["to"] != 3.0 {
		t.Errorf("json = %s", got)
	}
}

// Source: PaginatorTest::testCurrentPageIsResolvedUsingPageName
func TestSimpleResolvesCurrentPage(t *testing.T) {
	SetCurrentPageResolver(func(_ context.Context, name string) int { return map[string]int{"page": 3, "comments": 2}[name] })
	t.Cleanup(func() { SetCurrentPageResolver(nil) })
	p := NewSimple(context.Background(), []string{"item1", "item2", "item3"}, 2, 0, Options{PageName: "comments"})
	eq(t, "current", p.CurrentPage(), 2)
}

func TestSimpleMisc(t *testing.T) {
	p := NewSimple(context.Background(), []string{"a"}, 2, 1).HasMorePagesWhen(true)
	eq(t, "has more", p.HasMorePages(), true)
	eq(t, "on last", p.OnLastPage(), false)
	eq(t, "on first", p.OnFirstPage(), true)
	eq(t, "first/last", p.LastItem(), 1)
	eq(t, "next", p.NextPageURL(), "/?page=2")
	eq(t, "prev", p.PreviousPageURL(), "")
	p.SetPageName("p").WithPath("/x").Appends("q", 1).AppendsAll([]Param{{"p", 9}}).WithFragment("f")
	eq(t, "url", p.URL(0), "/x?q=1&p=1#f")
	eq(t, "range", len(p.GetURLRange(3, 1)), 3)
}

// --- UrlWindowTest -------------------------------------------------------------

func pagesOf(w []PageURL) []int {
	var out []int
	for _, p := range w {
		out = append(out, p.Page)
	}
	return out
}

func rangeInts(a, b int) []int {
	var out []int
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

// Source: UrlWindowTest::testPresenterCanDetermineIfThereAreAnyPagesToShow,
// testPresenterCanGetAUrlRangeForASmallNumberOfUrls
func TestWindowSmall(t *testing.T) {
	p := NewLengthAware(context.Background(), []string{"item1", "item2", "item3", "item4"}, 4, 2, 2)
	w := p.Window()
	eq(t, "has pages", w.HasPages(), true)
	if !slices.Equal(pagesOf(w.First), []int{1, 2}) || w.Slider != nil || w.Last != nil {
		t.Errorf("window = %+v", w)
	}
	eq(t, "url", w.First[0].URL, "/?page=1")
}

// Source: UrlWindowTest::testPresenterCanGetAUrlRangeForAWindowOfLinks
func TestWindowSlider(t *testing.T) {
	w := NewLengthAware(context.Background(), items(20), 20, 1, 12).Window()
	if !slices.Equal(pagesOf(w.First), []int{1, 2}) || !slices.Equal(pagesOf(w.Slider), rangeInts(9, 15)) || !slices.Equal(pagesOf(w.Last), []int{19, 20}) {
		t.Errorf("window = %v %v %v", pagesOf(w.First), pagesOf(w.Slider), pagesOf(w.Last))
	}
	w = NewLengthAware(context.Background(), items(20), 20, 1, 17).Window()
	if !slices.Equal(pagesOf(w.First), []int{1, 2}) || w.Slider != nil || !slices.Equal(pagesOf(w.Last), rangeInts(11, 20)) {
		t.Errorf("near end = %v %v %v", pagesOf(w.First), pagesOf(w.Slider), pagesOf(w.Last))
	}
	w = NewLengthAware(context.Background(), items(20), 20, 1, 3).Window()
	if !slices.Equal(pagesOf(w.First), rangeInts(1, 10)) || w.Slider != nil || !slices.Equal(pagesOf(w.Last), []int{19, 20}) {
		t.Errorf("near start = %v %v %v", pagesOf(w.First), pagesOf(w.Slider), pagesOf(w.Last))
	}
}

// Source: UrlWindowTest::testCustomUrlRangeForAWindowOfLinks
func TestWindowCustomOnEachSide(t *testing.T) {
	p := NewLengthAware(context.Background(), items(20), 20, 1, 8).OnEachSide(1)
	w := p.Window()
	if !slices.Equal(pagesOf(w.First), []int{1, 2}) || !slices.Equal(pagesOf(w.Slider), []int{7, 8, 9}) || !slices.Equal(pagesOf(w.Last), []int{19, 20}) {
		t.Errorf("window = %v %v %v", pagesOf(w.First), pagesOf(w.Slider), pagesOf(w.Last))
	}
	if NewLengthAware(context.Background(), items(1), 1, 1, 1).Window().HasPages() {
		t.Error("single page has pages")
	}
}

// --- mapping ---------------------------------------------------------------------

func TestMapLengthAware(t *testing.T) {
	p := NewLengthAware(context.Background(), []int{1, 2}, 4, 2, 1, Options{Path: "/n"})
	q := MapLengthAware(p, func(n int) string { return strings.Repeat("x", n) })
	if !slices.Equal(q.Items(), []string{"x", "xx"}) || q.Total() != 4 || q.Path() != "/n" || q.LastPage() != 2 {
		t.Errorf("mapped = %+v", q)
	}
	if _, err := MapLengthAwareErr(p, func(int) (string, error) { return "", context.Canceled }); err == nil {
		t.Error("expected error")
	}
	if _, err := MapSimpleErr(NewSimple(context.Background(), []int{1}, 1, 1), func(int) (int, error) { return 0, context.Canceled }); err == nil {
		t.Error("expected error")
	}
	l := lap().Through(strings.ToUpper)
	eq(t, "through", l.Items()[0], "ITEM1")
	l.AppendsAll([]Param{{"a", 1}}).WithQueryString()
	eq(t, "count", l.Count(), 4)
	eq(t, "not empty", l.IsNotEmpty(), true)
	if l.Context() == nil {
		t.Error("nil context")
	}
}
