package ui

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var fontStacks = map[string]string{
	"sans":    `ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",sans-serif`,
	"serif":   `ui-serif,Georgia,Cambria,"Times New Roman",serif`,
	"mono":    `ui-monospace,"SF Mono",Menlo,Consolas,"Liberation Mono",monospace`,
	"rounded": `ui-rounded,"SF Pro Rounded","Hiragino Maru Gothic ProN",Nunito,"Varela Round",system-ui,sans-serif`,
	"display": `"Avenir Next Condensed","Arial Narrow","Franklin Gothic Medium",Impact,"Trebuchet MS",system-ui,sans-serif`,
}

type mockCtx struct {
	spec        rolecontext.MockUISpec
	scr         rolecontext.MockScreen
	idx         int
	device      string
	now         time.Time
	th          rolecontext.MockTheme
	design      mockDesign
	designAsked string
}

func esc(s string) string { return html.EscapeString(s) }

func validColor(c, fallback string) string {
	if colorRe.MatchString(c) {
		return strings.ToLower(c)
	}
	return fallback
}

func safeTheme(t rolecontext.MockTheme) rolecontext.MockTheme {
	return rolecontext.MockTheme{
		Background: validColor(t.Background, "#0f172a"), Surface: validColor(t.Surface, "#1e293b"),
		Text: validColor(t.Text, "#f8fafc"), Muted: validColor(t.Muted, "#94a3b8"),
		Primary: validColor(t.Primary, "#6366f1"), Secondary: validColor(t.Secondary, "#ec4899"), Accent: validColor(t.Accent, "#f59e0b"),
	}
}

func rgb(hex string) (r, g, b float64) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)
}

func rgba(hex string, a float64) string {
	r, g, b := rgb(hex)
	return fmt.Sprintf("rgba(%d,%d,%d,%.2f)", int(r), int(g), int(b), a)
}

func mix(a, b string, t float64) string {
	ar, ag, ab := rgb(a)
	br, bg, bb := rgb(b)
	f := func(x, y float64) int { return int(math.Round(x + (y-x)*t)) }
	return fmt.Sprintf("#%02x%02x%02x", f(ar, br), f(ag, bg), f(ab, bb))
}

func readableOn(bg string) string {
	if rolecontext.Contrast(bg, "#ffffff") >= rolecontext.Contrast(bg, "#0b0b12") {
		return "#ffffff"
	}
	return "#0b0b12"
}

func (c *mockCtx) screenURL(id string) string {
	u := "?screen=" + id + "&device=" + c.device
	if c.designAsked != "" {
		u += "&design=" + c.designAsked
	}
	return u
}

func (c *mockCtx) nav(extra string) string {
	var b strings.Builder
	for i, s := range c.spec.Screens {
		cls := ""
		if i == c.idx {
			cls = ` class="on" aria-current="page"`
		}
		fmt.Fprintf(&b, `<a%s href="%s" data-screen="%s">%s</a>`, cls, esc(c.screenURL(s.ID)), esc(s.ID), esc(s.Name))
	}
	return b.String() + extra
}

const frameScript = `(function(){
var P=window.parent,cm=false,pins=[],active='';
function post(m){m.t12=1;P.postMessage(m,'*')}
function q(s,r){return Array.prototype.slice.call((r||document).querySelectorAll(s))}
q('[data-target]').forEach(function(el){var t=new Date(el.getAttribute('data-target'));function set(k,v){var n=el.querySelector('[data-u="'+k+'"]');if(n)n.textContent=String(v).padStart(2,'0')}
function tick(){var s=Math.max(0,Math.floor((t-Date.now())/1000));set('d',Math.floor(s/86400));set('h',Math.floor(s%86400/3600));set('m',Math.floor(s%3600/60));set('s',s%60)}tick();setInterval(tick,1000)});
q('[data-screen]').forEach(function(a){a.addEventListener('click',function(e){e.preventDefault();if(cm)return;post({type:'screen',id:a.getAttribute('data-screen')})})});
q('[data-toggle]').forEach(function(el){el.addEventListener('click',function(){el.classList.toggle('on')})});
q('[data-add]').forEach(function(b){b.addEventListener('click',function(){var c=document.querySelector('[data-cart]');if(c)c.textContent=String(+c.textContent+1);if(!b.hasAttribute('data-keep'))b.textContent='Added'})});
var game=document.querySelector('[data-game]');
if(game){var cells=q('.cell',game),score=0,left=20,timer=0,lit=-1,go=false,sc=game.querySelector('[data-score]'),tm=game.querySelector('[data-time]'),st=game.querySelector('[data-start]'),bar=game.querySelector('[data-bar]');function fill(){if(bar)bar.style.width=Math.max(0,left)/20*100+'%'}
function show(){if(lit>=0)cells[lit].classList.remove('lit');lit=Math.floor(Math.random()*cells.length);cells[lit].classList.add('lit')}
function end(){go=false;clearInterval(timer);if(lit>=0)cells[lit].classList.remove('lit');lit=-1;st.textContent='Play again'}
st.addEventListener('click',function(){if(cm)return;score=0;left=20;go=true;sc.textContent='0';tm.textContent=left;fill();show();st.textContent='Go!';clearInterval(timer);timer=setInterval(function(){left--;tm.textContent=left;fill();if(left<=0)end();else if(left%2===0)show()},1000)});
cells.forEach(function(c,i){c.addEventListener('click',function(){if(cm||!go||i!==lit)return;score++;sc.textContent=score;show()})})}
var gstage=document.querySelector('[data-game-stage]');
if(gstage){var hero=gstage.querySelector('[data-hero]'),shot=gstage.querySelector('[data-shot]'),bhp=gstage.querySelector('[data-boss-hp]'),hx=110,hy=196,hp=100;
function place(){if(hero)hero.setAttribute('transform','translate('+hx+','+hy+')')}
q('[data-stage-move]',gstage).forEach(function(b){b.addEventListener('click',function(){if(cm)return;hx=Math.max(40,Math.min(420,hx+Number(b.getAttribute('data-stage-move'))*28));place()})});
var jb=gstage.querySelector('[data-stage-jump]');if(jb)jb.addEventListener('click',function(){if(cm)return;hy=136;place();setTimeout(function(){hy=196;place()},240)});
var db=gstage.querySelector('[data-stage-dash]');if(db)db.addEventListener('click',function(){if(cm)return;hx=Math.min(420,hx+52);place()});
var fb=gstage.querySelector('[data-stage-fire]');if(fb)fb.addEventListener('click',function(){if(cm)return;if(shot){shot.setAttribute('transform','translate('+(hx-110)+','+(hy-196)+')');shot.style.opacity='1';setTimeout(function(){shot.style.opacity='0'},180)}hp=hp>20?hp-20:100;if(bhp)bhp.style.width=hp+'%'});
var keys={ArrowLeft:'[data-stage-move="-1"]',ArrowRight:'[data-stage-move="1"]',ArrowUp:'[data-stage-jump]',' ':'[data-stage-jump]',k:'[data-stage-dash]',K:'[data-stage-dash]',Shift:'[data-stage-dash]',j:'[data-stage-fire]',J:'[data-stage-fire]'};
document.addEventListener('keydown',function(e){var b=keys[e.key]&&gstage.querySelector(keys[e.key]);if(cm||!b||e.ctrlKey||e.metaKey||e.altKey)return;e.preventDefault();b.click()})}
function sel(el){var p=[];while(el&&el.nodeType===1&&el!==document.body&&p.length<7){var s=el.tagName.toLowerCase();if(el.id&&/^[A-Za-z][\w-]*$/.test(el.id)){p.unshift('#'+el.id);break}var i=1,x=el;while((x=x.previousElementSibling))if(x.tagName===el.tagName)i++;p.unshift(s+':nth-of-type('+i+')');el=el.parentElement}return 'body > '+p.join(' > ')}
function label(el){var t=el.getAttribute('aria-label')||el.getAttribute('alt')||(el.innerText||el.textContent||'');return t.replace(/\s+/g,' ').trim().slice(0,70)}
var hl=null;function clear(){if(hl){hl.classList.remove('t12-hl');hl=null}}
document.addEventListener('mouseover',function(e){if(!cm)return;var el=e.target;if(el.closest('#t12-pins'))return;clear();hl=el;el.classList.add('t12-hl')},true);
document.addEventListener('mouseout',function(e){if(cm&&e.target===hl)clear()},true);
document.addEventListener('click',function(e){if(!cm)return;var el=e.target;if(el.closest&&el.closest('.t12-pin'))return;e.preventDefault();e.stopPropagation();clear();
var r=el.getBoundingClientRect(),de=document.documentElement,w=Math.max(de.scrollWidth,1),h=Math.max(de.scrollHeight,1);
post({type:'pin',selector:sel(el),label:label(el),x:r.width?(e.clientX-r.left)/r.width:.5,y:r.height?(e.clientY-r.top)/r.height:.5,pageX:(e.clientX+scrollX)/w,pageY:(e.clientY+scrollY)/h,viewW:innerWidth,viewH:h})},true);
function typing(t){return !!t&&(t.isContentEditable||/^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))}
function tabbable(){return q('a[href],button,[tabindex]').filter(function(el){return el.tabIndex>=0&&el.offsetParent!==null})}
document.addEventListener('keydown',function(e){if(e.key==='Escape'&&dr&&!dr.hidden){e.preventDefault();show(false);return}if(e.defaultPrevented||e.ctrlKey||e.metaKey||e.altKey||typing(e.target))return;
if(e.key==='Tab'){var f=tabbable(),a=document.activeElement;if(!f.length||(!e.shiftKey&&a===f[f.length-1])||(e.shiftKey&&(a===f[0]||a===document.body||a===document.documentElement))){e.preventDefault();post({type:'tab',shift:e.shiftKey})}return}
if(e.key==='Escape'||e.key==='ArrowLeft'||e.key==='ArrowRight'||e.key==='c'||e.key==='C'){e.preventDefault();post({type:'key',key:e.key})}});
var layer=document.createElement('div');layer.id='t12-pins';document.body.appendChild(layer);
function draw(){layer.textContent='';var de=document.documentElement;pins.forEach(function(p){var x,y,el=null;try{el=document.querySelector(p.selector)}catch(_){}
if(el){var r=el.getBoundingClientRect();x=r.left+scrollX+r.width*p.x;y=r.top+scrollY+r.height*p.y}else{x=p.pageX*de.scrollWidth;y=p.pageY*de.scrollHeight}
var b=document.createElement('button');b.type='button';b.className='t12-pin'+(p.resolved?' done':'')+(p.id===active?' on':'');b.textContent=p.n;b.style.left=x+'px';b.style.top=y+'px';b.setAttribute('aria-label','Comment '+p.n);
b.addEventListener('click',function(e){e.stopPropagation();post({type:'focus',id:p.id})});layer.appendChild(b)})}
addEventListener('resize',draw);addEventListener('load',draw);
addEventListener('message',function(e){if(e.source!==P||!e.data||!e.data.t12)return;var m=e.data;
if(m.type==='mode'){cm=!!m.comment;document.documentElement.classList.toggle('t12-cm',cm);if(!cm)clear()}
if(m.type==='pins'){pins=m.pins||[];active=m.active||'';draw();if(m.scroll){var on=layer.querySelector('.t12-pin.on');if(on)scrollTo({top:Math.max(0,on.offsetTop-innerHeight/3),behavior:'smooth'})}}});
post({type:'ready',h:document.documentElement.scrollHeight});
})();`

func mockNote(msg string) string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Mock UI</title>` +
		`<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f8fafc;color:#0f172a;font-family:` + fontStacks["sans"] +
		`}p{max-width:28rem;padding:2rem;text-align:center;line-height:1.5}</style></head><body><p>` + esc(msg) + `</p></body></html>`
}

func renderMockUI(spec rolecontext.MockUISpec, screenID, device, design, nonce string, now time.Time) string {
	if len(spec.Screens) == 0 {
		return mockNote("This mock has no screens to show yet.")
	}
	idx := 0
	for i, s := range spec.Screens {
		if s.ID == screenID {
			idx = i
		}
	}
	switch device {
	case "tablet", "mobile":
	default:
		device = "desktop"
	}
	d := designFor(spec, design)
	if d.ID != design {
		design = ""
	}
	c := &mockCtx{spec: spec, scr: spec.Screens[idx], idx: idx, device: device, now: now, th: d.theme(spec.Theme), design: d, designAsked: design}
	th := c.th
	line := rgba(th.Text, .16)
	if !d.Brand {
		line = d.pal.BorderHex
		if d.dark {
			line = rgba(d.pal.BorderHex, .7)
		}
	}
	vars := fmt.Sprintf(`:root{--bg:%s;--surface:%s;--text:%s;--muted:%s;--primary:%s;--secondary:%s;--accent:%s;--on-primary:%s;--on-p:%s;--font:%s;--grad:linear-gradient(135deg,%s,%s);--glass:%s;--line:%s;--p-soft:%s;--chq-c:%s;--field:%s;%s}`,
		th.Background, th.Surface, th.Text, th.Muted, th.Primary, th.Secondary, th.Accent, readableOn(mix(th.Primary, th.Secondary, .5)), readableOn(th.Primary), d.font(spec.Font),
		th.Primary, th.Secondary, rgba(th.Text, .08), line, rgba(th.Primary, .18), rgba(th.Text, .08), mix(th.Background, th.Text, .05), d.statusVars(th.Background))
	css, body := c.template()
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html><html lang="en" data-device="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>%s%s%s%s</style></head><body class="t-%s" data-design="%s">%s<script nonce="%s">%s</script></body></html>`,
		device, esc(spec.Brand+" · "+c.scr.Name), vars, baseCSS, primitivesCSS, css, esc(spec.Template), d.ID, body, esc(nonce), frameScript)
	return b.String()
}
