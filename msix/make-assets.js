// Génère les images du paquet Microsoft Store (msix/Assets) à partir de winres/icon.svg, avec Chrome sans fenêtre.
// Usage : node msix/make-assets.js   (depuis le dossier outil/)
const fs = require('fs'), path = require('path'), os = require('os'), { execFileSync } = require('child_process');
const chrome = process.env.CHROME || 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const svg = fs.readFileSync(path.join(__dirname, '..', 'winres', 'icon.svg'), 'utf8');
const out = path.join(__dirname, 'Assets');
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'lbassets-'));

// [fichier, largeur, hauteur, taille de l'icône en % de la hauteur, avec le nom à droite]
const jobs = [];
for (const [s, k] of [[100, 1], [200, 2], [400, 4]]) {
  jobs.push([`Square44x44Logo.scale-${s}.png`, 44 * k, 44 * k, 100, false]);
  jobs.push([`Square150x150Logo.scale-${s}.png`, 150 * k, 150 * k, 66, false]);
  jobs.push([`StoreLogo.scale-${s}.png`, 50 * k, 50 * k, 100, false]);
}
for (const [s, k] of [[100, 1], [200, 2]]) jobs.push([`Wide310x150Logo.scale-${s}.png`, 310 * k, 150 * k, 62, true]);
for (const t of [16, 24, 32, 48, 256]) {
  jobs.push([`Square44x44Logo.targetsize-${t}.png`, t, t, 100, false]);
  jobs.push([`Square44x44Logo.targetsize-${t}_altform-unplated.png`, t, t, 100, false]);
}

for (const [name, w, h, pct, wide] of jobs) {
  const ic = Math.round(h * pct / 100);
  const html = `<!DOCTYPE html><html><head><style>html,body{margin:0;width:${w}px;height:${h}px;background:transparent;overflow:hidden}
body{display:flex;align-items:center;justify-content:center;gap:${Math.round(h * .08)}px;font-family:'Segoe UI',sans-serif}
svg{width:${ic}px;height:${ic}px;display:block}b{color:#fff;font-size:${Math.round(h * .2)}px;font-weight:700;letter-spacing:-.5px}</style></head>
<body>${svg}${wide ? '<b>Lastban</b>' : ''}</body></html>`;
  const f = path.join(tmp, 'a.html');
  fs.writeFileSync(f, html);
  execFileSync(chrome, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--force-device-scale-factor=1',
    '--default-background-color=00000000', `--window-size=${w},${h}`, `--screenshot=${path.join(out, name)}`, 'file:///' + f.split(path.sep).join('/')], { stdio: 'ignore' });
}
fs.rmSync(tmp, { recursive: true, force: true });
console.log(jobs.length + ' images dans ' + out);
