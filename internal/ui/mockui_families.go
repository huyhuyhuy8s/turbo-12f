package ui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func (c *mockCtx) frame(right, main, familyCSS string) (css, body string) {
	return layoutsCSS + familyCSS, fmt.Sprintf(`<div class="app"><header class="tb" data-k="topbar">%s<nav aria-label="Screens">%s</nav>%s</header><main class="mn">%s</main></div>`,
		c.brandMark(), c.nav(""), right, main)
}

func (c *mockCtx) appPage() (css, body string) { return c.frame("", c.composeScreen(), "") }

func (c *mockCtx) template() (css, body string) {
	s, layout := c.scr, layoutOf(c.scr)
	switch c.spec.Template {
	case rolecontext.TemplateMobileApp:
		return c.mobileApp()
	case rolecontext.TemplateCountdown:
		if s.Target != "" || layout == layoutList || layout == layoutCalendar {
			return c.frame("", c.countdownMain(), countdownCSS)
		}
	case rolecontext.TemplateGame:
		return c.gameTemplate(layout)
	case rolecontext.TemplateLanding:
		if layout == layoutList || layout == layoutChart {
			return c.frame("", c.landingMain(), landingCSS)
		}
	case rolecontext.TemplatePortfolio:
		switch layout {
		case layoutList:
			return c.frame("", c.portfolioMain(), plateCSS+portfolioCSS)
		case layoutDetail:
			return c.frame("", c.caseMain(), plateCSS+portfolioCSS)
		}
	case rolecontext.TemplateEcommerce:
		right := `<span class="tbr">Cart <b data-cart>0</b></span>`
		switch layout {
		case layoutList:
			return c.frame(right, c.shelfMain(), plateCSS+shopCSS)
		case layoutDetail:
			return c.frame(right, c.productMain(), plateCSS+shopCSS)
		}
		return c.frame(right, c.composeScreen(), "")
	}
	return c.appPage()
}

func (c *mockCtx) brandMark() string {
	r := []rune(c.spec.Brand)
	initial := "·"
	if len(r) > 0 {
		initial = strings.ToUpper(string(r[:1]))
	}
	first := c.spec.Screens[0].ID
	return fmt.Sprintf(`<a class="brand" href="%s" data-screen="%s"><i>%s</i><span>%s</span></a>`, esc(c.screenURL(first)), esc(first), esc(initial), esc(c.spec.Brand))
}

func cmpStr(a, fallback string) string {
	if a != "" {
		return a
	}
	return fallback
}

func (c *mockCtx) opening(actions, visual string) string {
	s := c.scr
	var b strings.Builder
	if visual != "" {
		b.WriteString(`<header class="hero split" data-k="hero"><div class="hcol">`)
	} else {
		b.WriteString(`<header class="hero" data-k="hero">`)
	}
	if s.Eyebrow != "" {
		fmt.Fprintf(&b, `<p class="eyb">%s</p>`, esc(s.Eyebrow))
	}
	fmt.Fprintf(&b, `<h1 class="display">%s</h1>`, esc(s.Headline))
	if s.Tagline != "" {
		fmt.Fprintf(&b, `<p class="lede">%s</p>`, esc(s.Tagline))
	}
	if actions != "" {
		fmt.Fprintf(&b, `<div class="acts-row">%s</div>`, actions)
	}
	if visual != "" {
		b.WriteString(`</div>` + visual)
	}
	b.WriteString(`</header>`)
	return b.String()
}

func (c *mockCtx) ctaButton(class string) string {
	if c.scr.Cta == "" {
		return ""
	}
	return fmt.Sprintf(`<button type="button" class="btn %s">%s</button>`, class, esc(c.scr.Cta))
}

func (c *mockCtx) nextLink() string {
	if c.idx+1 >= len(c.spec.Screens) {
		return ""
	}
	n := c.spec.Screens[c.idx+1]
	return fmt.Sprintf(`<a class="link" href="%s" data-screen="%s">%s%s</a>`, esc(c.screenURL(n.ID)), esc(n.ID), esc(n.Name), iconArrow)
}

func plate(i int) string {
	var shapes string
	switch i % 4 {
	case 0:
		shapes = `<circle cx="108" cy="52" r="34" style="fill:var(--primary);opacity:.85"/><rect x="22" y="78" width="72" height="8" rx="4" style="fill:var(--text);opacity:.14"/><rect x="22" y="94" width="44" height="8" rx="4" style="fill:var(--text);opacity:.14"/>`
	case 1:
		shapes = `<rect x="30" y="26" width="64" height="64" rx="10" style="fill:var(--secondary);opacity:.8"/><rect x="62" y="44" width="64" height="64" rx="10" style="fill:var(--primary);opacity:.7"/>`
	case 2:
		shapes = `<circle cx="80" cy="60" r="44" style="fill:none;stroke:var(--primary);stroke-width:2;opacity:.8"/><circle cx="80" cy="60" r="28" style="fill:none;stroke:var(--secondary);stroke-width:2;opacity:.8"/><circle cx="80" cy="60" r="12" style="fill:var(--primary);opacity:.85"/>`
	default:
		shapes = `<path d="M0 96 L70 24 L96 24 L26 96Z" style="fill:var(--primary);opacity:.8"/><path d="M52 120 L122 48 L148 48 L78 120Z" style="fill:var(--secondary);opacity:.8"/>`
	}
	return `<div class="plate"><svg viewBox="0 0 160 120" preserveAspectRatio="xMidYMid meet" aria-hidden="true">` + shapes + `</svg></div>`
}

var priceHead = regexp.MustCompile(`^\s*[$€£¥]?\s*\d[\d,]*(?:\.\d+)?\s*[kKmM]?`)

func priceOf(it rolecontext.MockItem) (q quantity, per string, ok bool) {
	q, ok = quantityOf(it.Meta)
	if !ok || q.Ratio || q.Unit == "" {
		return quantity{}, "", false
	}
	return q, strings.TrimSpace(strings.TrimPrefix(it.Meta, priceHead.FindString(it.Meta))), true
}

func pricedCount(items []rolecontext.MockItem) int {
	n := 0
	for _, it := range items {
		if _, _, ok := priceOf(it); ok {
			n++
		}
	}
	return n
}

func priceTag(it rolecontext.MockItem, class string) string {
	q, per, ok := priceOf(it)
	if !ok {
		return ""
	}
	out := fmt.Sprintf(`<span class="price num %s">%s</span>`, class, esc(money(q.Value, q.Unit)))
	if per != "" {
		out += fmt.Sprintf(` <span class="per">%s</span>`, esc(per))
	}
	return out
}

const landingCSS = `
.points{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr));gap:0 var(--s6);border-top:1px solid var(--line)}
.pt{padding:var(--s5) 0}
.pt .idx{color:var(--muted);font-size:var(--t-sm)}
.pt h3{margin:var(--s2) 0 var(--s1)}
.pt p{color:var(--muted);font-size:var(--t-sm)}
.plans{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr));gap:0 var(--s6)}
.plan{display:flex;flex-direction:column;align-items:flex-start;gap:var(--s2);padding:var(--s5) 0;border-top:1px solid var(--line)}
.plan p{color:var(--muted);font-size:var(--t-sm)}
.price{font-size:var(--t-title);font-weight:600;letter-spacing:-.03em}
.per{color:var(--muted);font-size:var(--t-sm)}
.plan .btn{margin-top:var(--s3)}
`

func (c *mockCtx) landingMain() string {
	s := c.scr
	var b strings.Builder
	b.WriteString(`<div class="page" data-layout="landing">`)
	plans := pricedCount(s.Items) >= 2
	if c.idx == 0 {
		b.WriteString(c.opening(c.ctaButton("lg")+c.nextLink(), plate(0)))
	} else {
		b.WriteString(c.pageHeader(layoutList, !plans))
	}
	if plans {
		b.WriteString(`<div class="plans" data-k="plans">`)
		for _, it := range s.Items {
			fmt.Fprintf(&b, `<article class="plan row-toggle"><h3>%s</h3>%s%s%s</article>`, esc(it.Title), priceTag(it, ""), pText(it.Text, ""), ghostIf(s.Cta))
		}
		b.WriteString(`</div>`)
	} else if len(s.Items) > 0 {
		b.WriteString(`<div class="points" data-k="points">`)
		for i, it := range s.Items {
			fmt.Fprintf(&b, `<article class="pt row-toggle"><span class="idx num">%02d</span><h3>%s</h3>%s</article>`, i+1, esc(it.Title), pText(it.Text, ""))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func pText(t, class string) string {
	if t == "" {
		return ""
	}
	if class != "" {
		class = ` class="` + class + `"`
	}
	return `<p` + class + `>` + esc(t) + `</p>`
}

func ghostIf(cta string) string {
	if cta == "" {
		return ""
	}
	return fmt.Sprintf(`<button type="button" class="btn ghost">%s</button>`, esc(cta))
}

const plateCSS = `
.plate{position:relative;aspect-ratio:4/3;overflow:hidden;border-radius:var(--r);background:var(--field)}
.plate svg{position:absolute;inset:0;width:100%;height:100%}
`

const portfolioCSS = `
.work{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,20rem),1fr));gap:var(--s6) var(--s5)}
.tile .tl{display:flex;align-items:baseline;justify-content:space-between;gap:var(--s3);margin-top:var(--s3)}
.tile p{color:var(--muted);font-size:var(--t-sm)}
.plate.wide{aspect-ratio:21/9}
.case{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);gap:var(--s7);align-items:start}
.case>div{display:flex;flex-direction:column;align-items:flex-start;gap:var(--s5)}
.case .prose{font-size:var(--t-xl)}
.facts{list-style:none;border-top:1px solid var(--line)}
.facts li{display:flex;flex-direction:column;gap:2px;padding:var(--s3) 0;border-bottom:1px solid var(--line)}
@container (max-width:48rem){.case{grid-template-columns:minmax(0,1fr);gap:var(--s5)}}
`

func (c *mockCtx) portfolioMain() string {
	s := c.scr
	var b strings.Builder
	b.WriteString(`<div class="page" data-layout="portfolio">`)
	if c.idx == 0 {
		b.WriteString(c.opening(c.ctaButton("lg"), ""))
	} else {
		b.WriteString(c.pageHeader(layoutList, true))
	}
	if len(s.Items) > 0 {
		b.WriteString(`<div class="work" data-k="work">`)
		for i, it := range s.Items {
			fmt.Fprintf(&b, `<article class="tile row-toggle">%s<div class="tl"><h3>%s</h3><span class="meta num">%s</span></div>%s</article>`, plate(i), esc(it.Title), esc(it.Meta), pText(it.Text, ""))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func (c *mockCtx) caseMain() string {
	s := c.scr
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="page" data-layout="case">%s<div class="plate wide" data-k="cover">%s</div><div class="case" data-k="case"><div>`, c.pageHeader(layoutDetail, false), strings.TrimSuffix(strings.TrimPrefix(plate(2), `<div class="plate">`), `</div>`))
	if s.Tagline != "" {
		fmt.Fprintf(&b, `<p class="prose">%s</p>`, esc(s.Tagline))
	}
	if cta := c.ctaButton("lg"); cta != "" {
		fmt.Fprintf(&b, `<div class="acts-row">%s</div>`, cta)
	}
	b.WriteString(`</div>`)
	if len(s.Items) > 0 {
		b.WriteString(`<ul class="facts">`)
		for _, it := range s.Items {
			fmt.Fprintf(&b, `<li><span class="lbl">%s</span><span>%s</span></li>`, esc(it.Title), esc(cmpStr(it.Text, it.Meta)))
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

const shopCSS = `
.shelf{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,15rem),1fr));gap:var(--s6) var(--s5)}
.product .plate{aspect-ratio:1}
.product h3{margin-top:var(--s3)}
.product p{color:var(--muted);font-size:var(--t-sm)}
.buy{display:flex;align-items:center;justify-content:space-between;gap:var(--s3);margin-top:var(--s3)}
.price{font-size:var(--t-md);font-weight:500}
.per{color:var(--muted);font-size:var(--t-sm)}
.pdp{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:var(--s7);align-items:start}
.pdp .plate{aspect-ratio:1}
.pdp .info{display:flex;flex-direction:column;align-items:flex-start;gap:var(--s4)}
.pdp .info .rows{align-self:stretch}
.price.big{font-size:var(--t-xl);font-weight:600}
@container (max-width:48rem){.pdp{grid-template-columns:minmax(0,1fr);gap:var(--s5)}}
`

func (c *mockCtx) shelfMain() string {
	s := c.scr
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="page" data-layout="shelf">%s`, c.pageHeader(layoutList, true))
	if len(s.Items) > 0 {
		b.WriteString(`<div class="shelf" data-k="products">`)
		for i, it := range s.Items {
			fmt.Fprintf(&b, `<article class="product row-toggle">%s<h3>%s</h3>%s<div class="buy">%s<button type="button" class="btn ghost" data-add>Add</button></div></article>`,
				plate(i), esc(it.Title), pText(it.Text, ""), cmpStr(priceTag(it, ""), `<span class="meta num">`+esc(it.Meta)+`</span>`))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func (c *mockCtx) productMain() string {
	s := c.scr
	var price string
	var facts []rolecontext.MockItem
	for _, it := range s.Items {
		if _, _, ok := priceOf(it); ok && price == "" && hasAny(words(it.Title), "price", "cost") {
			price = priceTag(it, "big")
			continue
		}
		facts = append(facts, it)
	}
	if price == "" {
		for i, it := range facts {
			if p := priceTag(it, "big"); p != "" {
				price, facts = p, append(facts[:i:i], facts[i+1:]...)
				break
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="page" data-layout="product"><div class="pdp" data-k="product">%s<div class="info">`, plate(0))
	if s.Eyebrow != "" {
		fmt.Fprintf(&b, `<p class="eyb">%s</p>`, esc(s.Eyebrow))
	}
	fmt.Fprintf(&b, `<h1>%s</h1>%s%s`, esc(s.Headline), price, pText(s.Tagline, "lede"))
	if s.Cta != "" {
		fmt.Fprintf(&b, `<button type="button" class="btn lg" data-add>%s</button>`, esc(s.Cta))
	}
	if len(facts) > 0 {
		b.WriteString(`<ul class="rows">`)
		for _, it := range facts {
			fmt.Fprintf(&b, `<li class="row"><span class="lbl">%s</span><span class="meta" style="max-width:none">%s</span></li>`, esc(it.Title), esc(cmpStr(it.Text, it.Meta)))
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</div></div></div>`)
	return b.String()
}

const countdownCSS = `
.clock{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));border-top:1px solid var(--line);border-bottom:1px solid var(--line)}
.clock>div{padding:var(--s6) var(--s4)}
.clock>div+div{border-left:1px solid var(--line)}
.clock b{display:block;font-size:var(--t-numeral);font-weight:600;line-height:1;letter-spacing:-.04em;font-variant-numeric:tabular-nums}
.clock span{display:block;margin-top:var(--s3);color:var(--muted);font-size:var(--t-sm)}
.when{display:flex;align-items:center;gap:var(--s2);color:var(--muted);font-size:var(--t-sm)}
.sched .t{flex:none;width:6rem;color:var(--muted);font-size:var(--t-sm)}
@container (max-width:36rem){.clock{grid-template-columns:repeat(2,minmax(0,1fr))}.clock>div:nth-child(3){border-left:0}.clock>div:nth-child(n+3){border-top:1px solid var(--line)}.sched .t{width:4.5rem}}
`

func (c *mockCtx) countdownTarget() time.Time {
	loc := c.now.Location()
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, strings.TrimSpace(c.scr.Target), loc); err == nil {
			return t
		}
	}
	if t, ok := rolecontext.ParseMockTarget(c.scr.Target); ok {
		return t
	}
	return time.Date(c.now.Year()+1, time.January, 1, 0, 0, 0, 0, loc)
}

func (c *mockCtx) countdownMain() string {
	s := c.scr
	t := c.countdownTarget()
	left := int(t.Sub(c.now).Seconds())
	started := left <= 0
	left = max(left, 0)
	var b strings.Builder
	b.WriteString(`<div class="page" data-layout="countdown">`)
	b.WriteString(c.opening("", ""))
	fmt.Fprintf(&b, `<div class="clock" data-k="clock" data-target="%s" role="timer">`, t.Format("2006-01-02T15:04:05"))
	for _, u := range []struct {
		k, label string
		v        int
	}{{"d", "Days", left / 86400}, {"h", "Hours", left % 86400 / 3600}, {"m", "Minutes", left % 3600 / 60}, {"s", "Seconds", left % 60}} {
		fmt.Fprintf(&b, `<div><b data-u="%s">%02d</b><span>%s</span></div>`, u.k, u.v, u.label)
	}
	b.WriteString(`</div>`)
	flag := ""
	if started {
		flag = `<i class="flag" aria-hidden="true"></i>`
	}
	fmt.Fprintf(&b, `<p class="when">%s%s</p>`, flag, esc(t.Format("2 January 2006, 15:04")))
	if len(s.Items) > 0 {
		b.WriteString(`<ul class="rows sched" data-k="schedule">`)
		for _, it := range s.Items {
			fmt.Fprintf(&b, `<li class="row row-toggle"><span class="t num">%s</span><div class="rt"><b>%s</b>%s</div></li>`, esc(it.Meta), esc(it.Title), small(it.Text))
		}
		b.WriteString(`</ul>`)
	}
	if cta := c.ctaButton("lg"); cta != "" {
		fmt.Fprintf(&b, `<div class="acts-row">%s%s</div>`, cta, c.nextLink())
	}
	b.WriteString(`</div>`)
	return b.String()
}

const gameCSS = `
.gm{display:grid;grid-template-columns:minmax(0,1fr) minmax(16rem,22rem);gap:var(--s7);align-items:start}
.board{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:var(--s2);width:min(100%,32rem);justify-self:center}
.cell{aspect-ratio:1;border-radius:var(--r);background:var(--field);box-shadow:inset 0 0 0 1px var(--line);transition:background .12s}
.cell.lit{background:var(--primary)}
.hud .row{align-items:baseline;justify-content:space-between}
.hud .big{font-size:var(--t-xl);font-weight:600;letter-spacing:-.02em}
.ctl{display:flex;flex-direction:column;gap:var(--s4)}
.ctl .bar{margin-top:0}
.ctl .btn{align-self:flex-start}
.ctl .rows .row{align-items:center}
.rank{width:1.5rem;color:var(--muted);font-size:var(--t-sm)}
.gcab{display:flex;flex-direction:column;border-radius:var(--r);background:var(--surface);box-shadow:inset 0 0 0 1px var(--line);overflow:hidden}
.gbg{width:100%;aspect-ratio:16/7;background:var(--bg);border-bottom:1px solid var(--line)}
.gtit{display:flex;flex-direction:column;align-items:flex-start;gap:var(--s3);padding:var(--s6)}
.ghud{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:var(--s4);padding:var(--s3) var(--s4);background:var(--bg);border-bottom:1px solid var(--line)}
.ghud-g{display:flex;flex-wrap:wrap;align-items:center;gap:var(--s4)}
.gstat{display:inline-flex;align-items:center;gap:var(--s2)}
.gbar{width:7rem;height:8px;border-radius:999px;background:var(--field);overflow:hidden;box-shadow:inset 0 0 0 1px var(--line)}
.gbar i{display:block;height:100%;background:var(--primary);transition:width .15s}
.gbar i.acc{background:var(--accent)}
.gbar i.sec{background:var(--secondary)}
.gstage{width:100%;aspect-ratio:16/8;background:var(--bg);border-bottom:1px solid var(--line)}
.gstage svg{width:100%;height:100%}
.gctrl{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:var(--s3);padding:var(--s3) var(--s4);background:var(--surface)}
.gpad{display:flex;flex-wrap:wrap;gap:var(--s2)}
.ggrid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,14rem),1fr));gap:var(--s4);margin-top:var(--s5)}
.gcard{display:flex;flex-direction:column;gap:var(--s2);padding:var(--s4);border-radius:var(--r);background:var(--surface);box-shadow:inset 0 0 0 1px var(--line)}
.gcard-head{display:flex;align-items:center;justify-content:space-between;gap:var(--s2)}
.gcard p{color:var(--muted);font-size:var(--t-sm)}
.gcard .plate{aspect-ratio:16/9}
@container (max-width:52rem){.gm{grid-template-columns:minmax(0,1fr);gap:var(--s5)}}
`

func isActionGame(spec rolecontext.MockUISpec) bool {
	if len(spec.Screens) == 0 {
		return false
	}
	s0 := spec.Screens[0]
	w := words(spec.Brand + " " + s0.Eyebrow + " " + s0.Headline + " " + s0.Tagline)
	return hasAny(w, "action", "platformer", "scroller", "shooter", "shmup", "metroidvania", "brawler")
}

// gameFrame draws a screen without the site's top bar: a game has no page nav, and the viewer's screen switcher moves between screens.
func gameFrame(main string) (css, body string) {
	return layoutsCSS + plateCSS + gameCSS, `<div class="app"><main class="mn">` + main + `</main></div>`
}

func (c *mockCtx) gameTemplate(layout string) (string, string) {
	if !isActionGame(c.spec) {
		if c.idx == 0 && (layout == layoutList || layout == layoutChart || layout == layoutBoard) {
			return c.frame("", c.gameMain(), gameCSS)
		}
		return c.appPage()
	}
	sw := screenWords(c.scr)
	isPlay := hasAny(sw, "play", "gameplay", "stage", "level", "arena", "battle", "combat", "fight")
	switch {
	case !isPlay && hasAny(sw, "title", "start", "home", "menu", "intro", "landing"):
		return gameFrame(c.gameTitleMain())
	case hasAny(sw, "select", "roster", "character", "weapon", "loadout", "armory", "upgrade", "mission"):
		return gameFrame(c.gameSelectMain())
	case layout == layoutForm || layout == layoutSettings || hasAny(sw, "score", "leaderboard", "over", "result", "rank", "control", "keybinding", "setting", "option", "audio", "pause"):
		return gameFrame(c.composeScreen())
	default:
		return gameFrame(c.gameStageMain())
	}
}

func (c *mockCtx) gameCards(items []rolecontext.MockItem, k string, emblems bool) string {
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="ggrid" data-k="%s">`, esc(k))
	for i, it := range items {
		b.WriteString(`<article class="gcard row-toggle">`)
		if emblems {
			b.WriteString(plate(i))
		}
		fmt.Fprintf(&b, `<div class="gcard-head"><h3>%s</h3>%s</div>`, esc(it.Title), meta("", it.Meta))
		if it.Text != "" {
			fmt.Fprintf(&b, `<p>%s</p>`, esc(it.Text))
		}
		b.WriteString(`</article>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func (c *mockCtx) gameTitleMain() string {
	s := c.scr
	var b strings.Builder
	b.WriteString(`<div class="page" data-layout="game-title"><section class="gcab" data-k="cabinet">`)
	b.WriteString(`<div class="gbg"><svg viewBox="0 0 640 280" preserveAspectRatio="xMidYMid slice" aria-hidden="true">`)
	b.WriteString(`<rect x="0" y="0" width="640" height="280" style="fill:var(--bg)"/>`)
	b.WriteString(`<rect x="0" y="216" width="640" height="64" style="fill:var(--surface)"/>`)
	b.WriteString(`<rect x="0" y="214" width="640" height="4" style="fill:var(--primary);opacity:.7"/>`)
	b.WriteString(`<rect x="44" y="96" width="58" height="118" style="fill:var(--surface)"/><rect x="116" y="64" width="76" height="150" style="fill:var(--surface)"/>`)
	b.WriteString(`<rect x="454" y="78" width="84" height="136" style="fill:var(--surface)"/><rect x="552" y="112" width="52" height="102" style="fill:var(--surface)"/>`)
	b.WriteString(`<polygon points="240,214 320,88 400,214" style="fill:var(--primary);opacity:.22"/>`)
	b.WriteString(`<circle cx="320" cy="118" r="38" style="fill:var(--primary);opacity:.85"/><circle cx="320" cy="118" r="18" style="fill:var(--accent)"/>`)
	b.WriteString(`<rect x="160" y="168" width="120" height="6" rx="3" style="fill:var(--secondary);opacity:.85"/>`)
	b.WriteString(`<rect x="360" y="168" width="120" height="6" rx="3" style="fill:var(--primary);opacity:.85"/>`)
	b.WriteString(`</svg></div><div class="gtit">`)
	if s.Eyebrow != "" {
		fmt.Fprintf(&b, `<p class="eyb">%s</p>`, esc(s.Eyebrow))
	}
	fmt.Fprintf(&b, `<h1>%s</h1>`, esc(s.Headline))
	if s.Tagline != "" {
		fmt.Fprintf(&b, `<p class="lede">%s</p>`, esc(s.Tagline))
	}
	acts := c.ctaButton("lg") + c.nextLink()
	if acts != "" {
		fmt.Fprintf(&b, `<div class="acts-row">%s</div>`, acts)
	}
	b.WriteString(`</div></section>`)
	b.WriteString(c.gameCards(s.Items, "modes", false))
	b.WriteString(`</div>`)
	return b.String()
}

func (c *mockCtx) gameSelectMain() string {
	s := c.scr
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="page" data-layout="game-select">%s`, c.pageHeader(layoutList, true))
	b.WriteString(c.gameCards(s.Items, "select", true))
	b.WriteString(`</div>`)
	return b.String()
}

func (c *mockCtx) gameStageMain() string {
	s := c.scr
	label := cmpStr(s.Cta, "Fire")
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="page" data-layout="game-stage">%s`, c.pageHeader(layoutList, false))
	b.WriteString(`<section class="gcab" data-game-stage>`)
	b.WriteString(`<div class="ghud" data-k="hud"><div class="ghud-g">`)
	b.WriteString(`<span class="gstat"><span class="lbl">HP</span><span class="gbar"><i data-hp style="width:88%"></i></span></span>`)
	b.WriteString(`<span class="gstat"><span class="lbl">WP</span><span class="gbar"><i class="acc" data-wp style="width:72%"></i></span></span>`)
	b.WriteString(`<span class="gstat"><span class="lbl">Lives</span><b class="num" data-lives>x3</b></span>`)
	b.WriteString(`</div><div class="ghud-g">`)
	b.WriteString(`<span class="gstat"><span class="lbl">Boss</span><span class="gbar"><i class="sec" data-boss-hp style="width:100%"></i></span></span>`)
	b.WriteString(`</div></div>`)
	b.WriteString(`<div class="gstage" data-k="stage"><svg viewBox="0 0 640 300" preserveAspectRatio="xMidYMid slice" role="img" aria-label="2D action stage viewport">`)
	b.WriteString(`<rect x="0" y="0" width="640" height="300" style="fill:var(--bg)"/>`)
	b.WriteString(`<rect x="36" y="72" width="54" height="172" style="fill:var(--surface);opacity:.65"/><rect x="112" y="48" width="70" height="196" style="fill:var(--surface);opacity:.55"/>`)
	b.WriteString(`<rect x="290" y="88" width="64" height="156" style="fill:var(--surface);opacity:.5"/><rect x="462" y="56" width="84" height="188" style="fill:var(--surface);opacity:.65"/>`)
	b.WriteString(`<rect x="0" y="244" width="640" height="56" style="fill:var(--surface)"/><rect x="0" y="242" width="640" height="4" style="fill:var(--primary);opacity:.7"/>`)
	b.WriteString(`<rect x="180" y="182" width="116" height="12" rx="4" style="fill:var(--primary);opacity:.55"/>`)
	b.WriteString(`<rect x="336" y="146" width="104" height="12" rx="4" style="fill:var(--primary);opacity:.55"/>`)
	b.WriteString(`<g data-hero transform="translate(110,196)"><rect x="4" y="14" width="24" height="22" rx="4" style="fill:var(--primary)"/><circle cx="16" cy="8" r="10" style="fill:var(--primary)"/><rect x="14" y="4" width="10" height="5" rx="2" style="fill:var(--accent)"/><rect x="26" y="18" width="14" height="7" rx="3" style="fill:var(--accent)"/><rect x="6" y="36" width="8" height="10" rx="2" style="fill:var(--text)"/><rect x="18" y="36" width="8" height="10" rx="2" style="fill:var(--text)"/></g>`)
	b.WriteString(`<g data-shot style="opacity:0"><rect x="156" y="214" width="54" height="6" rx="3" style="fill:var(--accent)"/><circle cx="212" cy="217" r="6" style="fill:var(--accent)"/></g>`)
	b.WriteString(`<g data-boss transform="translate(490,176)"><rect x="6" y="18" width="38" height="36" rx="6" style="fill:var(--secondary)"/><polygon points="25,2 44,22 6,22" style="fill:var(--secondary)"/><rect x="12" y="14" width="16" height="6" rx="2" style="fill:var(--accent)"/><rect x="10" y="54" width="11" height="12" rx="2" style="fill:var(--text)"/><rect x="29" y="54" width="11" height="12" rx="2" style="fill:var(--text)"/></g>`)
	b.WriteString(`</svg></div>`)
	fmt.Fprintf(&b, `<div class="gctrl" data-k="controls"><div class="gpad"><button type="button" class="btn ghost" data-stage-move="-1">Left</button><button type="button" class="btn ghost" data-stage-move="1">Right</button><button type="button" class="btn ghost" data-stage-jump>Jump</button><button type="button" class="btn ghost" data-stage-dash>Dash</button></div><button type="button" class="btn lg" data-stage-fire>%s</button></div>`, esc(label))
	b.WriteString(`</section>`)
	b.WriteString(c.gameCards(s.Items, "loadout", false))
	b.WriteString(`</div>`)
	return b.String()
}

func (c *mockCtx) gameMain() string {
	s := c.scr
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="page" data-layout="game">%s<div class="gm" data-game><div class="board" data-k="board">`, c.pageHeader(layoutList, false))
	for i := range 16 {
		fmt.Fprintf(&b, `<button type="button" class="cell" aria-label="Square %d"></button>`, i+1)
	}
	label := cmpStr(s.Cta, "Start")
	fmt.Fprintf(&b, `</div><div class="ctl"><ul class="rows hud" data-k="hud"><li class="row"><span class="lbl">Score</span><b class="num big" data-score>0</b></li><li class="row"><span class="lbl">Time</span><b class="num big" data-time>20</b></li><li class="row"><span class="lbl">Level</span><b class="num big">1</b></li></ul><div class="bar" role="img" aria-label="Time left"><i data-bar style="width:100%%"></i></div><button type="button" class="btn lg" data-start>%s</button>`, esc(label))
	if len(s.Items) > 0 {
		b.WriteString(`<ul class="rows" data-k="scores">`)
		for i, it := range s.Items {
			fmt.Fprintf(&b, `<li class="row row-toggle"><span class="rank num">%d</span><div class="rt"><b>%s</b>%s</div>%s</li>`, i+1, esc(it.Title), small(it.Text), meta("", it.Meta))
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</div></div></div>`)
	return b.String()
}

func (c *mockCtx) mobileApp() (string, string) {
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="stage"><div class="phone" data-k="phone"><div class="status"><b class="num">9:41</b></div><div class="scr">%s</div><nav class="tabbar" data-k="tabs" aria-label="Screens">`, c.composeScreen())
	for i, s := range c.spec.Screens {
		cls := ""
		if i == c.idx {
			cls = ` class="on" aria-current="page"`
		}
		fmt.Fprintf(&b, `<a%s href="%s" data-screen="%s"><i aria-hidden="true"></i><span>%s</span></a>`, cls, esc(c.screenURL(s.ID)), esc(s.ID), esc(s.Name))
	}
	b.WriteString(`</nav></div></div>`)
	return layoutsCSS + `
.stage{min-height:100vh;display:grid;place-items:center;padding:var(--s6) var(--s4);background:var(--field)}
.phone{position:relative;width:min(100%,24.5rem);min-height:48rem;border-radius:var(--r-phone);box-shadow:0 0 0 1px var(--line);background:var(--bg);display:flex;flex-direction:column;overflow:hidden}
.status{display:flex;justify-content:center;padding:var(--s3) var(--s5) var(--s1);font-size:var(--t-xs)}
.scr{flex:1;padding:var(--s4) var(--s4) var(--s5);font-family:var(--font)}
.scr .ph h1{font-size:var(--t-xl)}
.tabbar{position:sticky;bottom:0;display:flex;justify-content:space-around;padding:var(--s3) var(--s2) var(--s4);background:var(--bg);border-top:1px solid var(--line)}
.tabbar a{position:relative;display:flex;flex-direction:column;align-items:center;gap:var(--s1);min-width:3.5rem;color:var(--muted);font-size:var(--t-xs);font-weight:500}
.tabbar i{width:1.25rem;height:3px;border-radius:2px;background:var(--line)}
.tabbar a.on{color:var(--text)}.tabbar a.on i{background:var(--primary)}
@media(max-width:480px){.stage{padding:0;display:block}.phone{width:100%;min-height:100vh;border-radius:0;box-shadow:none}}
`, b.String()
}
