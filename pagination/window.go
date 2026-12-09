package pagination

// Window is the page link window of a length-aware paginator, the source
// framework's UrlWindow: the first pages, the pages around the current
// page (Slider) and the last pages. A nil part is not shown.
type Window struct {
	First  []PageURL
	Slider []PageURL
	Last   []PageURL
	pages  bool
}

// WindowPaginator is what MakeWindow needs from a paginator.
type WindowPaginator interface {
	CurrentPage() int
	LastPage() int
	OnEachSideCount() int
	GetURLRange(start, end int) []PageURL
}

// MakeWindow computes the link window of p.
func MakeWindow(p WindowPaginator) Window {
	onEachSide := p.OnEachSideCount()
	var w Window
	if p.LastPage() < onEachSide*2+8 {
		w = Window{First: p.GetURLRange(1, p.LastPage())}
	} else {
		w = urlSlider(p, onEachSide)
	}
	w.pages = p.LastPage() > 1
	return w
}

func urlSlider(p WindowPaginator, onEachSide int) Window {
	window := onEachSide + 4
	last := p.LastPage()
	cur := p.CurrentPage()
	if last <= 1 {
		return Window{}
	}
	// Close to the beginning: the first pages, then the last two.
	if cur <= window {
		return Window{First: p.GetURLRange(1, window+onEachSide), Last: finish(p)}
	}
	// Close to the end: the first two, then the last pages.
	if cur > last-window {
		return Window{First: start(p), Last: p.GetURLRange(last-(window+(onEachSide-1)), last)}
	}
	// Room on both sides: a slider around the current page.
	return Window{First: start(p), Slider: p.GetURLRange(cur-onEachSide, cur+onEachSide), Last: finish(p)}
}

func start(p WindowPaginator) []PageURL { return p.GetURLRange(1, 2) }

func finish(p WindowPaginator) []PageURL { return p.GetURLRange(p.LastPage()-1, p.LastPage()) }

// HasPages reports whether the paginator has more than one page.
func (w Window) HasPages() bool { return w.pages }
