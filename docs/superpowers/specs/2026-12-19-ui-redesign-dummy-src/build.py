import re, pathlib
src = pathlib.Path('/tmp/claude-0/s/754980184382/scratchpad/dummy-src')
ds = pathlib.Path('/tmp/claude-0/s/754980184382/scratchpad/ds/project')
tokens = (ds / 'tokens.css').read_text()
bundle = (ds / 'components/bundle.css').read_text()
imp = re.search(r'@import url\([^)]*\);', bundle).group(0)
bundle = bundle.replace(imp, '')
css = imp + '\n' + tokens + '\n' + bundle + '\n' + (src / 'app.css').read_text()
logo = pathlib.Path('/home/user/kontor/public/icon.svg').read_text().strip()
assert '`' not in logo and '${' not in logo
js = '\n'.join((src / f).read_text() for f in sorted(p.name for p in src.glob('0*.js')))
js = js.replace('/*LOGO*/', logo)
(src / 'bundle.js').write_text('{\n' + js + '\n}\n')
html = f'''<!DOCTYPE html>
<html lang="en" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kontor click dummy</title>
<meta name="claude:search" content="An interactive click dummy of a redesigned Kontor, a dark navy dashboard for Claude Code agents. It has a sidebar, a unified Fleet list of local, remote-control and cloud sessions, a Know-how view of vault notes linked to the agents that use them, a docked Kontor main session that steers everything, a GitHub inbox, pipeline, schedules, insights, a five-section settings dialog and a setup wizard. Toggle Notes to see why each design decision was made.">
<style>
{css}
</style>
</head>
<body>
<div class="app" id="app">
  <aside class="side" id="sidebar" aria-label="Sidebar"></aside>
  <div class="main">
    <header class="topbar" id="topbar"></header>
    <main class="pane" id="pane" tabindex="-1"></main>
  </div>
  <aside class="ks" id="dock" aria-label="Kontor session" hidden></aside>
  <footer class="k-statusbar stat" id="status"></footer>
</div>
<div id="layer"></div>
<div id="menu"></div>
<div id="toast" role="status" aria-live="polite"></div>
<div id="notes"></div>
<div id="notepop"></div>
<div id="tip" class="tip" role="tooltip" hidden></div>
<script>
{{
{js}
}}
</script>
</body>
</html>
'''
out = pathlib.Path('/tmp/claude-0/s/754980184382/scratchpad/dummy/index.html')
out.write_text(html)
print(out, len(html.encode()))
