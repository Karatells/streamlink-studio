package telegram

// dashboardTemplate has no external resources (widgets run without network access).
// All dynamic text goes through textContent, never innerHTML.
const dashboardTemplate = `<style>
:root{--c:var(--tg-theme-text-color,#222);--h:var(--tg-theme-hint-color,#888);--a:var(--tg-theme-button-color,#2f80ed);--b:var(--tg-theme-button-text-color,#fff);--f:var(--tg-theme-secondary-bg-color,rgba(128,128,128,.15));--e:var(--tg-theme-destructive-text-color,#d33)}
*{box-sizing:border-box}
#w{color:var(--c);display:flex;flex-direction:column;gap:10px}
.k{display:flex;gap:4px;background:var(--f);border-radius:12px;padding:3px}
.k button{flex:1;min-height:36px;border:0;border-radius:9px;background:none;color:var(--c);font:inherit;font-size:.93em;font-weight:600;padding:0 4px}
.k button.on{background:var(--a);color:var(--b)}
.r{display:flex;align-items:center;gap:10px;min-height:44px}
.v{width:34px;height:34px;border-radius:10px;flex:none;background:var(--f);display:flex;align-items:center;justify-content:center;font-weight:600}
.n{flex:1;min-width:0}.n div{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.h{color:var(--h);font-size:.85em;font-variant-numeric:tabular-nums}.s1{color:#1f9d55}.s2,.s3{color:var(--e)}
.r button{border:0;border-radius:10px;min-height:36px;min-width:84px;padding:0 10px;background:var(--a);color:var(--b);font:inherit;font-size:.9em}
.r button.x{background:var(--e);color:#fff}
.b{height:8px;border-radius:4px;background:var(--f);overflow:hidden;margin-top:6px}.b i{display:block;height:100%;background:var(--a)}
.l{display:flex;justify-content:space-between;align-items:center;gap:8px}.l span:first-child{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.g{display:flex;gap:8px;align-items:flex-end}.g div{flex:1;text-align:center}.g i{display:block;background:var(--a);border-radius:4px 4px 0 0}
.l button{border:0;background:none;color:var(--a);padding:2px 6px;font-size:1.2em}
</style><div id="w"></div><script>
var W=window.TelegramWidget,L=__L__,S=null,busy='',note='',tm=0,T='c';
try{T=localStorage.getItem('t')||'c'}catch(e){}
function E(p,t,c,x){var e=document.createElement(t);if(c)e.className=c;if(x!=null)e.textContent=x;if(p)p.appendChild(e);return e}
function P(n){return(n<10?'0':'')+n}
function D(s){s=Math.max(0,s|0);return(s/3600|0)+':'+P((s/60|0)%60)+':'+P(s%60)}
function J(x){try{var o=JSON.parse(x);return o&&o.v===1?o:null}catch(e){return null}}
function go(d){if(busy)return;busy=d;W.request(d).then(function(r){busy='';var o=r&&r.result?J(r.result):null;if(o){S=o;note=o.m||''}fin()},function(){busy='';note=L.err;fin()});draw()}
function fin(){draw();clearTimeout(tm);if(note)tm=setTimeout(function(){note='';draw()},3500)}
function bar(w,a,b,p){var d=E(w,'div'),l=E(d,'div','l');E(l,'span','',a);E(l,'span','h',b);E(E(d,'div','b'),'i').style.width=Math.max(0,Math.min(100,p))+'%'}
function chans(w){
S.c.forEach(function(c){
var r=E(w,'div','r');E(r,'div','v',(c[1][0]||'?').toUpperCase());var n=E(r,'div','n');E(n,'div','',c[1]);
var t=E(n,'div','h s'+c[2],[L.off,L.live,L.recs,L.prob][c[2]]);if(c[2]==2&&c[3])t.setAttribute('data-s',c[3]);
if(!S.ro&&!S.nq&&(c[2]==1||c[2]==2)){var q=c[2]==2?'stop':'rec',b=E(r,'button',q=='stop'?'x':'',L[q]);b.disabled=!!busy;b.onclick=function(){go(q+':'+c[0])}}});
if(!S.c.length)E(w,'div','h',L.none);if(S.x)E(w,'div','h',L.more.replace('{n}',S.x))}
function jobs(w){var a=S.w||[];a.forEach(function(j){bar(w,(L[j[0]]||j[0])+': '+j[1],j[2]==-1?L.wait:j[2]==-2?L.fail:j[2]==100?L.done:j[2]+'%',j[2])});if(!a.length)E(w,'div','h',L.nojobs)}
function disk(w){
if(S.d[1])bar(w,L.free.replace('{free}',S.d[0]).replace('{total}',S.d[1]),'',100-S.d[0]/S.d[1]*100);
var g=S.g||[],m=Math.max.apply(null,g.concat(.1));if(!g.length)return;E(w,'div','h',L.week);var b=E(w,'div','g');
g.forEach(function(v,i){var d=E(b,'div');E(d,'div','h',v);E(d,'i').style.height=Math.max(2,v/m*110)+'px';E(d,'div','h',new Date((S.ts||Date.now()/1000)*1000-(g.length-1-i)*864e5).toLocaleDateString(L.lang,{weekday:'short'}))})}
function draw(){
var w=document.getElementById('w');w.textContent='';if(!S){E(w,'div','h','…');return}
var k=E(w,'div','k');[['c',L.chans],['j',L.jobs_tab],['d',L.disk]].forEach(function(o){E(k,'button',o[0]==T?'on':'',o[1]).onclick=function(){T=o[0];try{localStorage.setItem('t',T)}catch(e){}draw()}});
(T=='j'?jobs:T=='d'?disk:chans)(w);
var f=E(w,'div','l h');E(f,'span','',note||(S.ro?L.ro+', ':'')+(S.ts?L.upd+' '+new Date(S.ts*1000).toLocaleTimeString(L.lang,{hour:'2-digit',minute:'2-digit'}):''));
if(!S.nq){var b=E(f,'button','','⟳');b.disabled=!!busy;b.onclick=function(){go('r')}}tick()}
function tick(){var n=Date.now()/1000;document.querySelectorAll('[data-s]').forEach(function(e){e.textContent=L.recs+' '+D(n-e.getAttribute('data-s'))})}
S=J(W.chatData);draw();setInterval(tick,1000);
W.onEvent('chatDataChanged',function(){var o=J(W.chatData);if(o){S=o;draw()}});
</script>`
