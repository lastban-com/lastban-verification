# Lastban-Verification

**English** · [Français](#français)

This is the full source code of **Lastban-Verification.exe**, the small tool a game server (Rust, Garry's Mod, CS2, Unturned...) protected by
[Lastban](https://lastban.com) asks you to run once. It is public so you can see exactly what you run.

## What it does

1. Asks for the 6-character code shown by the game server.
2. Finds your PC's **TPM 2.0 chip** (the security chip built into almost every PC since ~2016, the same one
   Windows 11 requires) and reads its **public** key and manufacturer certificate.
3. Sends that public data to Lastban, which replies with a cryptographic challenge only the real chip can
   solve. This is what makes spoofers and fake chips useless.
4. Shows the result and closes.

Every line is commented: start with [`main.go`](main.go), the whole check is in the `check()` function.
The window is [`ui.html`](ui.html) (built into the .exe, loads nothing from the internet) and [`gui_windows.go`](gui_windows.go).
No window on your PC? `Lastban-Verification.exe --console` does the same check in text mode.

## What it does NOT do

- ❌ No installation, nothing running in the background, nothing starting with Windows
- ❌ No administrator rights needed
- ❌ Does not read your files, games, browser, Discord or anything else
- ❌ Does not send your IP address, username, PC name or hardware list
- ❌ Never sees any private key: private keys cannot leave a TPM chip, by design

## What is sent, what is kept

| Sent to Lastban | Kept by Lastban |
|---|---|
| the code from the game server, the tool version, your Windows language (fr/en) | |
| the TPM's **public** key and its manufacturer certificate | only a keyed hash (fingerprint) of the public key |
| the public part of an attestation key, and the answer to the challenge | nothing |

## What it leaves on your PC

So that the next check is instant, the tool keeps:

- `%LOCALAPPDATA%\Lastban\ak.blob`: a reference to its key (useless on any other PC)
- `%LOCALAPPDATA%\Lastban\webview`: the cache of its window (Microsoft Edge WebView2, built into Windows)
- one key named `lastban-ak` inside your TPM (Windows "Microsoft Platform Crypto Provider")

To remove everything: `Lastban-Verification.exe --cleanup`

Installed from the Microsoft Store, the app keeps these files in its own folder and Windows deletes them when you
uninstall it. Only the `lastban-ak` key stays in the TPM (harmless); the GitHub `.exe` with `--cleanup` removes it.

## Check that the download is this code

The official `.exe` is **built by GitHub itself** from this code (see [`.github/workflows/release.yml`](.github/workflows/release.yml)),
never on our computers. Each [release](../../releases) lists the file's SHA-256.

- **Compare the fingerprint**: in PowerShell, `Get-FileHash .\Lastban-Verification.exe` must match `SHA256SUMS.txt` of the release.
- **Verify GitHub's signature**: `gh attestation verify Lastban-Verification.exe --repo lastban-com/lastban-verification`
- **Build it yourself**: install the Go version written in [`go.mod`](go.mod), then run
  `powershell -ExecutionPolicy Bypass -File build.ps1`. You get the exact same file, byte for byte.

## License and signing

MIT licence, see [`LICENSE`](LICENSE). How the Microsoft Store package and the official `.exe` are signed: [`CODE_SIGNING_POLICY.md`](CODE_SIGNING_POLICY.md).

## Questions, security issues

Found something that worries you? Open an [issue](../../issues), or for a security problem, contact us privately
on the Lastban Discord.

---

## Français

Voici le code source complet de **Lastban-Verification.exe**, le petit outil qu'un serveur de jeu (Rust, Garry's Mod, CS2, Unturned...) protégé par
[Lastban](https://lastban.com) te demande de lancer une fois. Il est public pour que tu voies exactement ce que tu lances.

### Ce qu'il fait

1. Il te demande le code de 6 caractères affiché par le serveur de jeu.
2. Il trouve la **puce TPM 2.0** de ton PC (la puce de sécurité présente sur presque tous les PC depuis 2016,
   celle que Windows 11 exige) et lit sa clé **publique** et le certificat du fabricant.
3. Il envoie ces données publiques à Lastban, qui répond par un défi cryptographique que seule la vraie puce
   peut résoudre. C'est ce qui rend les spoofers et les fausses puces inutiles.
4. Il affiche le résultat et se ferme.

Chaque ligne est commentée : commence par [`main.go`](main.go), toute la vérification est dans la fonction `check()`.
La fenêtre, c'est [`ui.html`](ui.html) (intégrée au .exe, ne charge rien depuis internet) et [`gui_windows.go`](gui_windows.go).
Pas de fenêtre sur ton PC ? `Lastban-Verification.exe --console` fait la même vérification en mode texte.

### Ce qu'il ne fait PAS

- ❌ Pas d'installation, rien en arrière-plan, rien au démarrage de Windows
- ❌ Pas besoin des droits administrateur
- ❌ Ne lit pas tes fichiers, tes jeux, ton navigateur, ton Discord ni rien d'autre
- ❌ N'envoie pas ton adresse IP, ton nom d'utilisateur, le nom du PC ni la liste de ton matériel
- ❌ Ne voit jamais aucune clé privée : une clé privée ne peut pas sortir d'une puce TPM, c'est le principe

### Ce qui est envoyé, ce qui est gardé

| Envoyé à Lastban | Gardé par Lastban |
|---|---|
| le code du serveur de jeu, la version de l'outil, la langue de ton Windows (fr/en) | |
| la clé **publique** de la puce et le certificat du fabricant | seulement une empreinte chiffrée (hash) de la clé publique |
| la partie publique d'une clé d'attestation, et la réponse au défi | rien |

### Ce qu'il laisse sur ton PC

Pour que la vérification suivante soit instantanée, l'outil garde :

- `%LOCALAPPDATA%\Lastban\ak.blob` : une référence vers sa clé (inutilisable sur un autre PC)
- `%LOCALAPPDATA%\Lastban\webview` : le cache de sa fenêtre (Microsoft Edge WebView2, intégré à Windows)
- une clé nommée `lastban-ak` dans ta puce TPM (« Microsoft Platform Crypto Provider » de Windows)

Pour tout supprimer : `Lastban-Verification.exe --cleanup`

Installée depuis le Microsoft Store, l'application garde ces fichiers dans son propre dossier et Windows les
supprime quand tu la désinstalles. Seule la clé `lastban-ak` reste dans la puce TPM (sans danger) ; le `.exe` de
GitHub avec `--cleanup` la retire.

### Vérifier que le fichier téléchargé est bien ce code

Le `.exe` officiel est **compilé par GitHub lui-même** à partir de ce code (voir [`.github/workflows/release.yml`](.github/workflows/release.yml)),
jamais sur nos ordinateurs. Chaque [version](../../releases) indique l'empreinte SHA-256 du fichier.

- **Comparer l'empreinte** : dans PowerShell, `Get-FileHash .\Lastban-Verification.exe` doit correspondre au `SHA256SUMS.txt` de la version.
- **Vérifier la signature de GitHub** : `gh attestation verify Lastban-Verification.exe --repo lastban-com/lastban-verification`
- **Le compiler toi-même** : installe la version de Go indiquée dans [`go.mod`](go.mod), puis lance
  `powershell -ExecutionPolicy Bypass -File build.ps1`. Tu obtiens exactement le même fichier, octet pour octet.

### Licence et signature

Licence MIT, voir [`LICENSE`](LICENSE). Comment le paquet Microsoft Store et le `.exe` officiel sont signés : [`CODE_SIGNING_POLICY.md`](CODE_SIGNING_POLICY.md).

### Questions, failles de sécurité

Un truc t'inquiète ? Ouvre une [issue](../../issues), ou pour une faille de sécurité, contacte-nous en privé sur le Discord Lastban.
