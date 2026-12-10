# Code signing policy

**English** · [Français](#français)

## What is signed, and by whom

- **Microsoft Store package** (`.msix`): built from this repository by GitHub Actions
  ([`.github/workflows/release.yml`](.github/workflows/release.yml), script [`msix/pack.ps1`](msix/pack.ps1))
  when a version tag is pushed, then submitted to the Microsoft Store, which checks it and signs it with
  Microsoft's certificate. This is the recommended way to install the tool.
- **`Lastban-Verification.exe`** on the GitHub release page: not signed with a certificate (Windows may show a
  SmartScreen warning). Instead, GitHub signs a **build attestation** proving that the file was built by
  GitHub from this public code: `gh attestation verify Lastban-Verification.exe --repo lastban-com/lastban-verification`.
  The build is reproducible: `build.ps1` gives a byte-for-byte identical file.

Nothing built on a personal computer is ever published.

## Team roles

- **Committers and reviewers:** members of the [lastban-com](https://github.com/lastban-com) organization
- **Approvers:** the owners of the [lastban-com](https://github.com/lastban-com) organization, who alone submit
  packages to the Microsoft Store. All members use multi-factor authentication.

## Privacy

This program sends data only to the Lastban server (lastban.com), and only when the user runs it to check
their PC for a game server: the 6-character code shown by the game, the tool version, the Windows display
language, the **public** key and manufacturer certificate of the PC's TPM chip, and the answer to a
cryptographic challenge. It sends nothing else and runs nothing in the background. Details are in the
[README](README.md#what-is-sent-what-is-kept) and the [Lastban privacy policy](https://lastban.com/privacy.html).

---

## Français

- **Paquet Microsoft Store** (`.msix`) : compilé à partir de ce dépôt par GitHub Actions lors de la publication
  d'une version, puis soumis au Microsoft Store, qui le vérifie et le signe avec le certificat de Microsoft.
  C'est la façon recommandée d'installer l'outil.
- **`Lastban-Verification.exe`** sur la page des versions GitHub : pas signé par un certificat (Windows peut
  afficher un avertissement SmartScreen). À la place, GitHub signe une **attestation de compilation** qui prouve
  que le fichier a été compilé par GitHub à partir de ce code public. La compilation est reproductible.

Rien de compilé sur un ordinateur personnel n'est publié. Seuls les propriétaires de l'organisation
[lastban-com](https://github.com/lastban-com) soumettent les paquets au Microsoft Store, et tous les membres
utilisent la double authentification.

Confidentialité : le programme n'envoie des données qu'au serveur Lastban (lastban.com), uniquement quand
l'utilisateur le lance pour vérifier son PC : le code affiché par le jeu, la version de l'outil, la langue de
Windows, la clé **publique** et le certificat fabricant de la puce TPM, et la réponse à un défi
cryptographique. Rien d'autre. Détails dans le [README](README.md#ce-qui-est-envoyé-ce-qui-est-gardé) et la
[politique de confidentialité](https://lastban.com/fr/privacy.html).
