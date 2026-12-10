// Captures d'écran de la fiche Microsoft Store (msix/store/screenshots), faites avec la vraie page ui.html.
// Usage : node msix/make-screenshots.js   (depuis le dossier outil/)
const fs = require('fs'), path = require('path'), os = require('os'), { execFileSync } = require('child_process');
const chrome = process.env.CHROME || 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const root = path.join(__dirname, '..');
const ui = fs.readFileSync(path.join(root, 'ui.html'), 'utf8');
const icon = fs.readFileSync(path.join(root, 'winres', 'icon.svg'), 'utf8');
const version = (fs.readFileSync(path.join(root, 'main.go'), 'utf8').match(/version\s*=\s*"([\d.]+)"/) || [])[1] || '';
const out = path.join(__dirname, 'store', 'screenshots');
fs.mkdirSync(out, { recursive: true });
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'lbshots-'));

function shot(html, w, h, file, scale) {
  const f = path.join(tmp, 'p.html');
  fs.writeFileSync(f, html);
  execFileSync(chrome, ['--headless=new', '--disable-gpu', '--hide-scrollbars', `--force-device-scale-factor=${scale}`, '--allow-file-access-from-files',
    `--window-size=${w},${h}`, '--virtual-time-budget=3000', `--screenshot=${file}`, 'file:///' + f.split(path.sep).join('/')], { stdio: 'ignore' });
}

// La fenêtre de l'outil dans un état donné (script exécuté après celui de la page).
function windowPNG(lang, state) {
  const boot = `<script>window.LB=${JSON.stringify({ lang, version, code: state === 'code' ? 'K7Q2MX' : '' })};</script>`;
  const fr = lang === 'fr';
  const after = {
    code: 'document.activeElement && document.activeElement.blur();',
    run: `ui.done(1,${JSON.stringify(fr ? 'Puce TPM 2.0 trouvée (Intel)' : 'TPM 2.0 chip found (Intel)')});
          ui.done(2,${JSON.stringify(fr ? 'Serveur Lastban joint' : 'Lastban server reached')});
          ui.step(3,${JSON.stringify(fr ? 'Preuve cryptographique par la puce' : 'Cryptographic proof by the chip')});
          show("s-run");`,
    ok: `ui.result({kind:"ok",title:${JSON.stringify(fr ? 'PC vérifié ! Retourne sur Rust : tu entres sur Mon Serveur dans quelques secondes.' :
          'PC verified! Go back to Rust: you get into My Server within a few seconds.')}});`
  }[state];
  const still = state === 'ok' ? '<style>*{transition:none!important;animation:none!important}</style>' : '';
  const html = ui.replace('<head>', '<head>' + boot).replace('</head>', still + '</head>').replace('</body>', `<script>${after}</script></body>`);
  const name = `w-${lang}-${state}.html`;
  fs.writeFileSync(path.join(tmp, name), html);
  return name; // affichée dans un cadre de la page composée, à côté dans le même dossier
}

const text = {
  fr: [
    ['code', 'Entre le code affiché dans le jeu', 'Rust, Garry’s Mod, CS2, Unturned : six caractères, et c’est parti.'],
    ['run', 'La puce TPM de ton PC prouve qui elle est', 'Quelques secondes. L\'outil lit seulement la carte d\'identité de la puce.'],
    ['ok', 'C’est bon, retourne jouer', 'Tu entres sur le serveur tout seul, sans te reconnecter.']
  ],
  en: [
    ['code', 'Enter the code shown in the game', 'Rust, Garry’s Mod, CS2, Unturned: six characters and you are done.'],
    ['run', 'Your PC\'s TPM chip proves who it is', 'A few seconds. The tool only reads the chip\'s identity card.'],
    ['ok', 'Done: go back to playing', 'You get into the server on your own, no reconnect.']
  ]
};

let n = 0;
for (const lang of ['fr', 'en']) {
  text[lang].forEach(([state, title, lead], i) => {
    const img = windowPNG(lang, state);
    const page = `<!DOCTYPE html><html><head><meta charset="utf-8"><style>
html,body{margin:0;width:1920px;height:1080px;overflow:hidden;font-family:'Segoe UI',system-ui,sans-serif;color:#fff}
body{background:radial-gradient(1200px 700px at 78% 40%,#2a1620 0%,transparent 60%),radial-gradient(900px 600px at 10% 90%,#151c2e 0%,transparent 70%),#0b0d12;
display:flex;align-items:center;justify-content:center;gap:120px}
.txt{width:700px}.brand{display:flex;align-items:center;gap:16px;font-size:30px;font-weight:700;margin-bottom:56px;color:#dfe3ec}
.brand svg{width:56px;height:56px}h1{font-size:64px;line-height:1.08;margin:0 0 28px;letter-spacing:-1px}
p{font-size:28px;line-height:1.45;color:#a9b0c0;margin:0}.dots{display:flex;gap:10px;margin-top:56px}
.dots i{width:12px;height:12px;border-radius:6px;background:#39404f}.dots i.on{background:#ff4b55;width:36px}
.win{width:460px;border-radius:12px;overflow:hidden;box-shadow:0 40px 120px rgba(0,0,0,.6),0 0 0 1px rgba(255,255,255,.08);background:#0f1218;transform:scale(1.35);transform-origin:center}
.bar{height:32px;display:flex;align-items:center;gap:8px;padding:0 12px;font-size:12px;color:#c9cfdb;background:#1a1f2a}
.bar svg{width:16px;height:16px}.bar span{flex:1}.bar b{font-weight:400;color:#8b93a5;letter-spacing:14px}
.win iframe{display:block;width:460px;height:640px;border:0}</style></head><body>
<div class="txt"><div class="brand">${icon}Lastban</div><h1>${title}</h1><p>${lead}</p>
<div class="dots">${[0, 1, 2].map(k => `<i class="${k === i ? 'on' : ''}"></i>`).join('')}</div></div>
<div class="win"><div class="bar">${icon}<span>Lastban - ${lang === 'fr' ? 'Vérification du PC' : 'PC check'}</span><b>–✕</b></div><iframe src="${img}"></iframe></div>
</body></html>`;
    shot(page, 1920, 1080, path.join(out, `${lang}-${i + 1}-${state}.png`), 1);
    n++;
  });
}
fs.rmSync(tmp, { recursive: true, force: true });
console.log(n + ' captures dans ' + out);
