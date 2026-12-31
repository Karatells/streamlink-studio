package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

// Clips: a piece of a video is cut in the panel and comes to the chat. The place
// is chosen in a widget, or with buttons where widgets are not available.

const (
	publicLimit = 49 << 20   // api.telegram.org takes files of up to 50 MB from bots
	ownLimit    = 1900 << 20 // a Bot API server of your own: 2000 MB
	clipWait    = 30 * time.Minute
	curveBins   = 72
)

var clipLengths = []int{15, 30, 60, 120}

func (t *Bot) videoLimit() int64 {
	if t.limit > 0 {
		return t.limit
	}
	if strings.HasPrefix(t.base, "https://api.telegram.org") {
		return publicLimit
	}
	return ownLimit
}

// clipVerbs are the buttons that work in the background or need their message.
var clipVerbs = map[string]bool{"m": true, "p": true, "v": true, "x": true, "z": true, "vd": true}

// pressClip answers a button about clips. msg is the message of the button, 0
// if the message has to stay as it is.
func (t *Bot) pressClip(s store.Settings, uid, msg int64, data string) (sc screen, note string) {
	part := strings.SplitN(data, ":", 3)
	for len(part) < 3 {
		part = append(part, "")
	}
	if !s.TelegramControl && part[0] != "vd" {
		return screen{}, t.tr(s, "tg_ro")
	}
	it, ok := t.itemByHash(part[1])
	if !ok {
		return screen{}, t.tr(s, "tgm_gone")
	}
	switch part[0] {
	case "m":
		if it.Recording {
			return screen{}, t.tr(s, "tg_file_busy")
		}
		if t.sendMoments(s, uid, it) {
			return screen{}, ""
		}
		start := 0
		if ms, _ := t.itemMoments(it, 0); len(ms) > 0 {
			start = int(ms[0].Start)
		}
		return t.pickScreen(s, it, start, 30), ""
	case "p":
		start, length := clipRange(part[2])
		return t.pickScreen(s, it, start, length), ""
	case "v":
		start, length := clipRange(part[2])
		return screen{}, t.startClip(s, uid, it, start, length)
	case "x":
		if _, err := t.trash(it.Ref); err != nil {
			return screen{}, err.Error()
		}
		if msg != 0 {
			t.remove(uid, msg)
		}
		return screen{}, t.tr(s, "tgm_trashed")
	case "z", "vd":
		return screen{}, t.background(s, uid, func() { t.sendItem(s, uid, msg, it, part[0] == "z") })
	}
	return screen{}, ""
}

// clipRange reads "start.length".
func clipRange(v string) (start, length int) {
	a, b, _ := strings.Cut(v, ".")
	start, _ = strconv.Atoi(a)
	length, _ = strconv.Atoi(b)
	if length < 1 || length > 600 {
		length = 30
	}
	return max(start, 0), length
}

func (t *Bot) remove(chat, msg int64) {
	_ = t.call(context.Background(), t.token(), "deleteMessage", map[string]any{"chat_id": chat, "message_id": msg}, nil, 10*time.Second)
}

// background runs one job at a time for a person.
func (t *Bot) background(s store.Settings, uid int64, f func()) (note string) {
	t.mu.Lock()
	busy := t.clipping[uid]
	t.clipping[uid] = true
	t.mu.Unlock()
	if busy {
		return t.tr(s, "tgm_clip_busy")
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				t.m.Log.Add(store.Channel{}, "system", "error", "telegram handler crashed", fmt.Sprint(r))
			}
			t.mu.Lock()
			delete(t.clipping, uid)
			t.mu.Unlock()
		}()
		f()
	}()
	return t.tr(s, "tgm_clip_wait")
}

// ------------------------------------------------------------ choosing

// itemMoments returns the moments of a video and its chat messages.
func (t *Bot) itemMoments(it studio.LibItem, dur float64) ([]chat.Moment, []chat.Message) {
	path, err := t.m.RefPath(it.Ref)
	if err != nil {
		return nil, nil
	}
	msgs, err := chat.ReadJSONL(filepath.Join(filepath.Dir(path), chat.Name(chat.Stem(it.Name), "jsonl")))
	if err != nil || len(msgs) == 0 {
		return nil, nil
	}
	return chat.Detect(msgs, dur, 5, ""), msgs
}

func momentName(m chat.Moment) string { return clip(strings.Join(m.Top, " "), 24) }

func (t *Bot) duration(it studio.LibItem) float64 {
	path, err := t.m.RefPath(it.Ref)
	if err != nil {
		return 0
	}
	return t.m.ProbeDuration(path)
}

func secs(n int) string { return clock(time.Duration(n) * time.Second) }

func (t *Bot) length(s store.Settings, n int) string {
	if n >= 60 && n%60 == 0 {
		return t.tr(s, "tgm_min", "n", num(n/60))
	}
	return t.tr(s, "tgm_sec", "n", num(n))
}

// pickScreen chooses the piece with ordinary buttons.
func (t *Bot) pickScreen(s store.Settings, it studio.LibItem, start, length int) screen {
	dur := t.duration(it)
	if dur > 0 {
		start = max(0, min(start, int(dur)-length))
	}
	h := "p:" + hashRef(it.Ref) + ":"
	at := func(start, length int) string { return h + num(max(start, 0)) + "." + num(length) }
	sc := screen{title: t.tr(s, "tgm_clip"), icon: "✂️", sub: clip(itemName(it), 120), rows: []row{
		{k: t.tr(s, "tgm_clip_from"), v: secs(start)}, {k: t.tr(s, "tgm_clip_to"), v: secs(start + length)}}}
	ms, _ := t.itemMoments(it, dur)
	for _, m := range ms {
		sc.list = append(sc.list, item{orText(momentName(m), t.tr(s, "tgm_moment")), at(int(m.Start), length), secs(int(m.Start))})
	}
	move := func(d int) tgBtn {
		sign, n := "−", -d
		if d > 0 {
			sign, n = "+", d
		}
		return tgBtn{T: sign + t.length(s, n), D: at(start+d, length)}
	}
	var lens []tgBtn
	for _, n := range clipLengths {
		b := tgBtn{T: t.length(s, n), D: at(start, n)}
		if n == length {
			b.S = "primary"
		}
		lens = append(lens, b)
	}
	sc.kbd = kbd{{move(-600), move(-60), move(-10)}, {move(10), move(60), move(600)}, lens,
		{{T: t.tr(s, "tgm_clip_go"), D: "v:" + hashRef(it.Ref) + ":" + num(start) + "." + num(length), S: "success"}}}
	return sc
}

// ------------------------------------------------------------ making

func (t *Bot) startClip(s store.Settings, uid int64, it studio.LibItem, start, length int) (note string) {
	if it.Recording {
		return t.tr(s, "tg_file_busy")
	}
	return t.background(s, uid, func() { t.makeClip(s, uid, it, start, length) })
}

func (t *Bot) makeClip(s store.Settings, uid int64, it studio.LibItem, start, length int) {
	what := secs(start) + ", " + t.length(s, length)
	status, _ := t.put(uid, 0, screen{title: t.tr(s, "tgm_clip_cutting"), icon: "✂️", sub: clip(itemName(it), 120) + "\n" + what}, true)
	fail := func(err error) {
		t.m.Log.Add(store.Channel{}, "job", "warn", "clip from Telegram failed: "+it.Ref, err.Error())
		_, _ = t.put(uid, status, screen{title: t.tr(s, "tgm_clip_failed"), icon: "❌", sub: clip(err.Error(), 300)}, true)
	}
	end := float64(start + length)
	if dur := t.duration(it); dur > 0 {
		if float64(start) >= dur {
			fail(errors.New("the video is shorter"))
			return
		}
		end = min(end, dur)
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipWait)
	defer cancel()
	j, err := t.m.Clip(it.Ref, float64(start), end, "clip_"+strings.ReplaceAll(secs(start), ":", "-"))
	if err == nil {
		j2, werr := t.m.WaitJob(ctx, j.ID)
		j, err = &j2, werr
	}
	if err != nil {
		fail(err)
		return
	}
	t.m.LibraryChanged()
	made, ok := t.itemByRef(j.Output)
	if !ok {
		fail(errors.New("the clip is gone"))
		return
	}
	t.m.Log.Add(store.Channel{}, "job", "info", "clip made from Telegram: "+j.Output, "")
	kb := kbd{{{T: t.tr(s, "tgm_clip_other"), D: "+p:" + hashRef(it.Ref) + ":" + num(start) + "." + num(length)}, {T: t.tr(s, "tgm_to_trash"), D: "x:" + hashRef(made.Ref)}}}
	t.deliverVideo(s, uid, status, made, itemName(it)+"\n"+what, kb, false)
}

// sendItem sends a video of the library.
func (t *Bot) sendItem(s store.Settings, uid, msg int64, it studio.LibItem, squeeze bool) {
	if !squeeze {
		msg = 0 // the screen of the video stays
	}
	t.deliverVideo(s, uid, msg, it, itemName(it), kbd{{{T: t.tr(s, "tgm_to_trash"), D: "x:" + hashRef(it.Ref)}}}, squeeze)
}

// deliverVideo sends a video in place of the message status. A file that is too
// large for a bot is compressed only if the person agrees.
func (t *Bot) deliverVideo(s store.Settings, uid, status int64, it studio.LibItem, caption string, kb kbd, squeeze bool) {
	path, err := t.m.RefPath(it.Ref)
	limit := t.videoLimit()
	tooBig := func() {
		_, _ = t.put(uid, status, screen{title: t.tr(s, "tgm_big", "limit", t.size(s, limit)), icon: "📦",
			sub: t.tr(s, "tgm_big_text", "name", clip(stem(it.Name), 80), "size", t.size(s, it.Size)),
			kbd: kbd{{{T: t.tr(s, "tgm_big_go"), D: "z:" + hashRef(it.Ref), S: "primary"}}, {{T: t.tr(s, "tgm_big_no"), D: "i:" + hashRef(it.Ref) + ":" + inCard}}}}, true)
	}
	if err == nil && it.Size > limit && !squeeze {
		tooBig()
		return
	}
	if err == nil && it.Size > limit {
		status, _ = t.put(uid, status, screen{title: t.tr(s, "tgm_squeezing"), icon: "📦", sub: clip(stem(it.Name), 120)}, true)
		if path, err = t.m.Fit(it.Ref, limit); err == nil {
			defer os.Remove(path)
			caption += "\n" + t.tr(s, "tgm_squeezed")
		}
	}
	if err == nil {
		err = t.sendVideo(s, uid, it.Ref, path, caption, kb)
	}
	var te *tgError
	switch {
	case err == nil:
		if status != 0 {
			t.remove(uid, status)
		}
	case errors.As(err, &te) && te.Code == http.StatusRequestEntityTooLarge && !squeeze:
		tooBig()
	default:
		t.m.Log.Add(store.Channel{}, "system", "warn", "telegram: the video could not be sent: "+it.Ref, err.Error())
		_, _ = t.put(uid, status, screen{title: t.tr(s, "tgm_send_failed"), icon: "❌", sub: clip(err.Error(), 300), note: t.tr(s, "tgm_in_panel")}, true)
	}
}

func (t *Bot) sendVideo(s store.Settings, uid int64, ref, path, caption string, kb kbd) error {
	title, rest, _ := strings.Cut(caption, "\n")
	v := t.m.VideoInfo(path)
	p := map[string]any{"chat_id": uid, "video": "attach://video", "supports_streaming": true, "parse_mode": "HTML",
		"caption": strings.TrimSpace("<b>" + esc(clip(title, 200)) + "</b>\n" + esc(rest)), "disable_notification": t.silent(uid, modeSound)}
	if v.Width > 0 && v.Height > 0 {
		p["width"], p["height"] = v.Width, v.Height
	}
	if v.Duration > 0 {
		p["duration"] = int(v.Duration + 0.5)
	}
	if m := kb.markup(); m != nil {
		p["reply_markup"] = m
	}
	files := map[string]string{"video": path}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if pic, err := t.m.Frame(ctx, ref); err == nil {
		files["cover"], p["cover"] = pic, "attach://cover"
	}
	err := t.callRetry("sendVideo", p, files, nil)
	var te *tgError
	if errors.As(err, &te) && te.Code == 400 && p["cover"] != nil { // better without the picture than not at all
		delete(files, "cover")
		delete(p, "cover")
		err = t.callRetry("sendVideo", p, files, nil)
	}
	return err
}

// ------------------------------------------------------------ widget

type momentsState struct {
	V int     `json:"v"`
	H string  `json:"h"`           // which video
	T string  `json:"t"`           // its title
	S string  `json:"s,omitempty"` // whose and when
	D int     `json:"d"`           // its length in seconds
	C string  `json:"c,omitempty"` // chat activity, a digit of base 36 for each part
	M [][]any `json:"m,omitempty"` // moments: start, peak, words
}

// curve packs the activity into one letter for each part of the video.
func curve(bins []int) string {
	top := 1
	for _, n := range bins {
		top = max(top, n)
	}
	var b strings.Builder
	for _, n := range bins {
		b.WriteString(strconv.FormatInt(int64(n*35/top), 36))
	}
	return b.String()
}

func (t *Bot) momentsData(it studio.LibItem) string {
	dur := t.duration(it)
	st := momentsState{V: 1, H: hashRef(it.Ref), T: clip(itemName(it), 60), D: int(dur), S: clip(it.Streamer, 30) + ", " + it.Started.Local().Format("02.01.2006 15:04")}
	ms, msgs := t.itemMoments(it, dur)
	if len(msgs) > 0 {
		st.C = curve(chat.Curve(msgs, dur, curveBins))
	}
	for _, m := range ms {
		st.M = append(st.M, []any{int(m.Start), int(m.Peak), momentName(m)})
	}
	out := jsonCompact(st)
	for len(out) > 1000 && len(st.M) > 0 {
		st.M = st.M[:len(st.M)-1]
		out = jsonCompact(st)
	}
	return out
}

// sendMoments sends the widget; false means that widgets are not available.
func (t *Bot) sendMoments(s store.Settings, chat int64, it studio.LibItem) bool {
	if t.duration(it) < 1 {
		return false
	}
	labels := map[string]string{}
	for _, k := range []string{"go", "earlier", "later", "wait", "err", "chat", "start"} {
		labels[k] = t.tr(s, "tgm_wm_"+k)
	}
	lens := []any{}
	for _, n := range clipLengths {
		lens = append(lens, []any{n, t.length(s, n)})
	}
	h := strings.NewReplacer("__L__", jsonCompact(labels), "__N__", jsonCompact(lens)).Replace(momentsTemplate)
	err := t.call(context.Background(), t.token(), "sendWidget", map[string]any{"chat_id": chat, "html": h, "chat_data": t.momentsData(it),
		"allow_queries": true, "caption": t.tr(s, "tgm_wm_caption", "name", clip(itemName(it), 80)), "disable_notification": true}, nil, 20*time.Second)
	if err != nil {
		t.m.Log.Add(store.Channel{}, "system", "info", "telegram: the widget of moments was refused, using buttons", err.Error())
	}
	return err == nil
}

// momentsTemplate: no resources from outside, and all text goes through textContent.
const momentsTemplate = `<style>
:root{--c:var(--tg-theme-text-color,#222);--h:var(--tg-theme-hint-color,#888);--a:var(--tg-theme-button-color,#2f80ed);--b:var(--tg-theme-button-text-color,#fff);--f:var(--tg-theme-secondary-bg-color,rgba(128,128,128,.15))}
*{box-sizing:border-box}
#w{color:var(--c);display:flex;flex-direction:column;gap:10px}
.t{font-weight:600;overflow-wrap:anywhere}.h{color:var(--h);font-size:.85em}
.g{position:relative;height:84px;touch-action:pan-y}
.g svg{position:absolute;left:0;top:0;width:100%;height:100%}
.m{position:absolute;width:40px;height:40px;margin:-20px 0 0 -20px;padding:0;border:0;background:none;display:flex;align-items:center;justify-content:center}
.m i{width:14px;height:14px;border-radius:50%;background:var(--a);border:2px solid var(--tg-theme-bg-color,#fff)}
.m.on i{background:var(--c)}
.r{display:flex;gap:6px;justify-content:space-between;align-items:baseline}
.r span,.n{font-variant-numeric:tabular-nums}
.k{display:flex;gap:6px}
.k button{flex:1;min-height:40px;border:0;border-radius:10px;background:var(--f);color:var(--c);font:inherit;font-size:.93em;padding:0 4px}
.k button.on,.k button.p{background:var(--a);color:var(--b);font-weight:600}
</style><div id="w"></div><script>
var W=window.TelegramWidget,L=__L__,N=__N__,S=null,a=0,l=30,sel=-1,busy=false,note='',R=null,X=null;
try{S=JSON.parse(W.chatData)}catch(e){}
function E(p,t,c,x){var e=document.createElement(t);if(c)e.className=c;if(x!=null)e.textContent=x;p.appendChild(e);return e}
function V(p,t,o){var e=document.createElementNS('http://www.w3.org/2000/svg',t);for(var k in o)e.setAttribute(k,o[k]);p.appendChild(e);return e}
function P(n){return(n<10?'0':'')+n}
function D(s){s|=0;return(s/3600|0)+':'+P((s/60|0)%60)+':'+P(s%60)}
function name(){return sel>=0&&S.m[sel][2]?S.m[sel][2]:L.start}
function set(v,i){a=Math.max(0,Math.min(Math.round(v),Math.max(0,S.d-l)));sel=i==null?-1:i;note=''}
function mark(){R.setAttribute('x',a/S.d*300);R.setAttribute('width',Math.max(2,Math.min(l,S.d)/S.d*300));X.firstChild.textContent=name();X.lastChild.textContent=D(a)+' – '+D(Math.min(S.d,a+l))}
function send(){if(busy)return;busy=true;note=L.wait;W.request('clip:'+S.h+':'+a+'.'+l).then(function(r){busy=false;note=r&&r.result||'';draw()},function(){busy=false;note=L.err;draw()});draw()}
function B(p,x,c,f){var b=E(p,'button',c,x);b.onclick=f;return b}
function draw(){
var w=document.getElementById('w');w.textContent='';if(!S)return;
var t=E(w,'div');E(t,'div','t',S.t);E(t,'div','h',S.s);
var g=E(w,'div','g'),v=V(g,'svg',{viewBox:'0 0 300 84',preserveAspectRatio:'none'}),c=S.c||'',n=c.length,y=[],q='';
for(var i=0;i<n;i++){y[i]=80-parseInt(c[i],36)*2;q+=' '+(i+.5)*300/n+','+y[i]}
if(n)V(v,'polygon',{points:'0,84'+q+' 300,84',style:'fill:var(--a);fill-opacity:.35'});
V(v,'rect',{x:0,y:81,width:300,height:3,style:'fill:var(--h)'});
R=V(v,'rect',{y:0,height:84,style:'fill:var(--a);fill-opacity:.4'});
var down=false;function at(e){var b=g.getBoundingClientRect();set((e.clientX-b.left)/b.width*S.d);mark()}
g.onpointerdown=function(e){down=true;at(e)};g.onpointermove=function(e){if(down)at(e)};
g.onpointerup=function(){down=false;draw()};g.onpointercancel=function(){down=false;draw()};
(S.m||[]).forEach(function(m,i){var b=E(g,'button',i==sel?'m on':'m');E(b,'i');b.style.left=m[1]/S.d*100+'%';b.style.top=Math.max(14,n?y[Math.min(n-1,m[1]/S.d*n|0)]:40)+'px';
b.onpointerdown=b.onpointerup=function(e){e.stopPropagation()};b.onclick=function(){set(m[0],i);draw()}});
var z=E(w,'div','r h');E(z,'span','','0:00:00');if(n)E(z,'span','',L.chat);E(z,'span','',D(S.d));
X=E(w,'div','r');E(X,'span','t');E(X,'span','h');mark();
var k=E(w,'div','k');B(k,L.earlier,'',function(){set(a-10,sel);draw()});B(k,L.later,'',function(){set(a+10,sel);draw()});
k=E(w,'div','k');N.forEach(function(o){B(k,o[1],o[0]==l?'on':'',function(){l=o[0];set(a,sel);draw()})});
k=E(w,'div','k');B(k,L.go,'p',send).disabled=busy;
if(note)E(w,'div','h',note)}
if(S&&S.m&&S.m.length){var best=0;set(S.m[best][0],best)}draw();
</script>`
