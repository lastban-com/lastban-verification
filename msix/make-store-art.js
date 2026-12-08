// Génère les images de la fiche Microsoft Store (msix/store/art) à partir de winres/icon.svg, avec Chrome sans fenêtre.
// Usage : node msix/make-store-art.js   (depuis le dossier outil/)
const fs = require('fs'), path = require('path'), os = require('os'), { execFileSync } = require('child_process');
const chrome = process.env.CHROME || 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const svg = fs.readFileSync(path.join(__dirname, '..', 'winres', 'icon.svg'), 'utf8');
const out = path.join(__dirname, 'store', 'art');
fs.mkdirSync(out, { recursive: true });
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'lbart-'));

// [fichier, largeur, hauteur, taille de l'icône en % de la largeur, avec le nom en dessous]
const jobs = [
  ['box-1080.png', 1080, 1080, 44, true],
  ['poster-1440x2160.png', 1440, 2160, 46, true],
  ['tile-300.png', 300, 300, 66, false],
];

for (const [name, w, h, pct, title] of jobs) {
  const ic = Math.round(w * pct / 100);
  const html = `<!DOCTYPE html><html><head><style>html,body{margin:0;width:${w}px;height:${h}px;overflow:hidden}
body{background:radial-gradient(circle at 50% 40%,#2d3447 0%,#1d2230 70%);display:flex;flex-direction:column;align-items:center;
justify-content:center;gap:${Math.round(w * .06)}px;font-family:'Segoe UI',sans-serif}
svg{width:${ic}px;height:${ic}px;display:block}b{color:#fff;font-size:${Math.round(w * .11)}px;font-weight:700;letter-spacing:-1px}
i{color:#ff4b55;font-style:normal;font-size:${Math.round(w * .045)}px;font-weight:600;letter-spacing:2px;text-transform:uppercase}</style></head>
<body>${svg}${title ? '<b>Lastban</b><i>Verification</i>' : ''}</body></html>`;
  const f = path.join(tmp, 'a.html');
  fs.writeFileSync(f, html);
  execFileSync(chrome, ['--headless=new', '--disable-gpu', '--hide-scrollbars', '--force-device-scale-factor=1',
    `--window-size=${w},${h}`, `--screenshot=${path.join(out, name)}`, 'file:///' + f.split(path.sep).join('/')], { stdio: 'ignore' });
}
fs.rmSync(tmp, { recursive: true, force: true });
console.log(jobs.length + ' images dans ' + out);
