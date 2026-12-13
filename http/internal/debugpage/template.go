package debugpage

import "html/template"

var tmpl = template.Must(template.New("debug").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>{{.Message}}</title>
<style>
:root{--bg:#f3f4f6;--card:#fff;--fg:#111827;--muted:#6b7280;--line:#e5e7eb;--accent:#dc2626;--hl:#fef3c7;--app:#2563eb;--code:#f9fafb;--badge:#eef2ff}
@media (prefers-color-scheme:dark){:root{--bg:#0f172a;--card:#1e293b;--fg:#e2e8f0;--muted:#94a3b8;--line:#334155;--accent:#f87171;--hl:#422006;--app:#60a5fa;--code:#0f172a;--badge:#312e81}}
*{box-sizing:border-box}
body{margin:0;font-family:ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,Arial,sans-serif;background:var(--bg);color:var(--fg);font-size:14px}
.mono,pre,code,td{font-family:ui-monospace,Menlo,Consolas,monospace}
header{background:var(--card);padding:1.5rem 2rem;border-bottom:1px solid var(--line)}
.type{font-size:.875rem;color:var(--accent)}
h1{margin:.5rem 0 0;font-size:1.5rem;font-weight:600;word-break:break-word;white-space:pre-wrap}
.meta{margin-top:.75rem;display:flex;flex-wrap:wrap;gap:.5rem;align-items:center}
.badge{background:var(--badge);border-radius:.25rem;padding:.125rem .5rem;font-size:.8125rem;word-break:break-all}
.status{background:var(--accent);color:#fff}
button{font:inherit;cursor:pointer;background:var(--card);color:var(--fg);border:1px solid var(--line);border-radius:.375rem;padding:.375rem .75rem}
nav{display:flex;gap:.25rem;padding:0 2rem;background:var(--card);border-bottom:1px solid var(--line)}
nav button{border:0;border-bottom:2px solid transparent;border-radius:0;padding:.75rem 1rem;color:var(--muted)}
nav button.on{border-bottom-color:var(--accent);color:var(--fg)}
.js .tab{display:none}.js .tab.on{display:block}
section{background:var(--card);margin:1.25rem 2rem;padding:1rem 1.25rem;border-radius:.5rem;border:1px solid var(--line)}
h2{margin:0 0 .75rem;font-size:.75rem;text-transform:uppercase;letter-spacing:.05em;color:var(--muted)}
table{border-collapse:collapse;font-size:.8125rem;width:100%}
td{padding:.25rem .5rem;vertical-align:top;border-top:1px solid var(--line);word-break:break-all}
td.k{width:16rem;color:var(--muted)}
details.frame{border-top:1px solid var(--line)}
details.frame summary{padding:.375rem .25rem;cursor:pointer;list-style-position:inside}
details.frame.app summary .fn{color:var(--app);font-weight:600}
details.frame:not(.app) summary{color:var(--muted)}
details.frame.handler summary .fn{color:var(--accent);font-weight:600}
.loc{font-size:.75rem;color:var(--muted);margin-left:1.25rem;word-break:break-all}
.kind{font-size:.6875rem;text-transform:uppercase;border:1px solid var(--line);border-radius:.25rem;padding:0 .25rem;margin-left:.5rem}
pre{margin:.25rem 0 .75rem;background:var(--code);border:1px solid var(--line);border-radius:.25rem;overflow-x:auto;font-size:.8125rem;line-height:1.5}
pre span{display:block;padding:0 .5rem;white-space:pre}
pre span.cur{background:var(--hl)}
pre i{display:inline-block;width:3.5rem;color:var(--muted);font-style:normal;user-select:none}
a{color:var(--app)}
.note{color:var(--muted)}
textarea#md{display:none}
</style>
</head>
<body>
<header>
<div class="type mono">{{.Type}}</div>
<h1>{{.Message}}</h1>
<div class="meta">
<span class="badge status">{{.Status}}</span>
<span class="badge mono">{{.Method}} {{.URL}}</span>
<span class="badge">{{.GoVersion}}</span>
{{if .AppName}}<span class="badge">{{.AppName}}</span>{{end}}
{{if .Environment}}<span class="badge">env: {{.Environment}}</span>{{end}}
{{if .Version}}<span class="badge">framework {{.Version}}</span>{{end}}
<button type="button" id="copy">Copy as Markdown</button>
</div>
</header>
<nav id="tabs">
<button type="button" class="on" data-tab="stack">Stack</button>
<button type="button" data-tab="request">Request</button>
<button type="button" data-tab="context">Context</button>
</nav>
<div id="stack" class="tab on">
{{if .Chain}}<section><h2>Error chain</h2><table>{{range .Chain}}<tr><td class="k" style="padding-left:{{.Indent}}">{{.Type}}{{if .Note}}<span class="kind">{{.Note}}</span>{{end}}</td><td>{{.Message}}</td></tr>{{end}}</table></section>{{end}}
<section><h2>Stack</h2>
{{if .Frames}}<div class="note">{{.AppFrames}} application frame(s) of {{len .Frames}}; framework, Go and dependency frames are collapsed.</div>
{{range .Frames}}{{template "frame" .}}{{end}}{{else}}<div class="note">{{.StackNote}}</div>{{end}}
</section>
{{if .Returned}}<section id="returned"><h2>Returned to the framework at</h2><div class="note">{{.ReturnedNote}}</div>
{{range .Returned}}{{template "frame" .}}{{end}}
</section>{{end}}
</div>
<div id="request" class="tab">
<section><h2>Request</h2><table>
<tr><td class="k">Method</td><td>{{.Method}}</td></tr>
<tr><td class="k">URL</td><td>{{.URL}}</td></tr>
{{with .Route}}{{if .Name}}<tr><td class="k">Route name</td><td>{{.Name}}</td></tr>{{end}}
{{if .URI}}<tr><td class="k">Route pattern</td><td>{{range $i, $m := .Methods}}{{if $i}}|{{end}}{{$m}}{{end}} {{.URI}}</td></tr>{{end}}
{{range .Params}}<tr><td class="k">Route parameter {{.Name}}</td><td>{{.Value}}</td></tr>{{end}}{{end}}
{{if .UserID}}<tr><td class="k">Authenticated user</td><td>{{.UserID}}</td></tr>{{end}}
</table></section>
<section><h2>Request headers</h2><table>{{range .Headers}}<tr><td class="k">{{.Name}}</td><td>{{.Value}}</td></tr>{{end}}</table></section>
{{if .Query}}<section><h2>Query</h2><table>{{range .Query}}<tr><td class="k">{{.Name}}</td><td>{{.Value}}</td></tr>{{end}}</table></section>{{end}}
{{if .Form}}<section><h2>Body</h2><table>{{range .Form}}<tr><td class="k">{{.Name}}</td><td>{{.Value}}</td></tr>{{end}}</table></section>{{end}}
</div>
<div id="context" class="tab">
<section><h2>Application</h2><table>
{{if .AppName}}<tr><td class="k">Name</td><td>{{.AppName}}</td></tr>{{end}}
{{if .Environment}}<tr><td class="k">Environment</td><td>{{.Environment}}</td></tr>{{end}}
{{if .Version}}<tr><td class="k">Framework version</td><td>{{.Version}}</td></tr>{{end}}
{{range .Runtime}}<tr><td class="k">{{.Name}}</td><td>{{.Value}}</td></tr>{{end}}
</table></section>
{{if .Queries}}<section><h2>Queries</h2><table>{{range .Queries}}<tr><td class="k">{{.Connection}} · {{.Time}}</td><td>{{.SQL}}{{if .Bindings}}<br><span class="note">{{.Bindings}}</span>{{end}}</td></tr>{{end}}</table></section>{{end}}
</div>
<textarea id="md" readonly>{{.Markdown}}</textarea>
<script>
(function(){
var d=document;d.body.className='js';
var bs=d.querySelectorAll('#tabs button');
for(var i=0;i<bs.length;i++){bs[i].onclick=function(){
for(var j=0;j<bs.length;j++){bs[j].className='';d.getElementById(bs[j].getAttribute('data-tab')).className='tab';}
this.className='on';d.getElementById(this.getAttribute('data-tab')).className='tab on';};}
var c=d.getElementById('copy');
c.onclick=function(){
var t=d.getElementById('md');
function done(){c.textContent='Copied';setTimeout(function(){c.textContent='Copy as Markdown';},1500);}
function fallback(){t.style.display='block';t.select();try{d.execCommand('copy');done();}catch(e){}t.style.display='';}
if(navigator.clipboard){navigator.clipboard.writeText(t.value).then(done,fallback);}else{fallback();}
};
})();
</script>
</body>
</html>
{{define "frame"}}<details class="frame{{if .IsApp}} app{{end}}{{if .Handler}} handler{{end}}"{{if .Open}} open{{end}}><summary><span class="fn mono">{{.Func}}</span>{{if .Handler}}<span class="kind">returned the error</span>{{end}}{{if not .IsApp}}<span class="kind">{{.Kind}}</span>{{end}}
<div class="loc mono">{{if .Link}}<a href="{{.Link}}">{{.Location}}</a>{{else}}{{.Location}}{{end}}</div></summary>
{{if .Snippet}}<pre>{{range .Snippet}}<span{{if .Current}} class="cur"{{end}}><i>{{.N}}</i>{{.Text}}</span>{{end}}</pre>{{end}}
</details>
{{end}}`))
