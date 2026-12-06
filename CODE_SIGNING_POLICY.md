# Code signing policy

**English** · [Français](#français)

Free code signing provided by [SignPath.io](https://about.signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).

## What is signed

Only `Lastban-Verification.exe`, built from this repository by GitHub Actions
([`.github/workflows/release.yml`](.github/workflows/release.yml)) when a version tag is pushed.
Nothing built on a personal computer is ever signed.

## Team roles

- **Committers and reviewers:** members of the [lastban-com](https://github.com/lastban-com) organization
- **Approvers:** the owners of the [lastban-com](https://github.com/lastban-com) organization

Every signing request is approved manually by an approver. All members use multi-factor authentication
on GitHub and SignPath.

## Privacy

This program sends data only to the Lastban server (lastban.com), and only when the user runs it to check
their PC for a FiveM server: the 6-character code shown in FiveM, the tool version, the Windows display
language, the **public** key and manufacturer certificate of the PC's TPM chip, and the answer to a
cryptographic challenge. It sends nothing else and runs nothing in the background. Details are in the
[README](README.md#what-is-sent-what-is-kept) and the [Lastban privacy policy](https://lastban.com/privacy.html).

---

## Français

Signature de code gratuite fournie par [SignPath.io](https://about.signpath.io/), certificat de la [SignPath Foundation](https://signpath.org/).

Seul `Lastban-Verification.exe` est signé, compilé à partir de ce dépôt par GitHub Actions lors de la
publication d'une version. Rien de compilé sur un ordinateur personnel n'est signé. Chaque signature est
approuvée à la main par un propriétaire de l'organisation [lastban-com](https://github.com/lastban-com),
et tous les membres utilisent la double authentification.

Confidentialité : le programme n'envoie des données qu'au serveur Lastban (lastban.com), uniquement quand
l'utilisateur le lance pour vérifier son PC : le code affiché dans FiveM, la version de l'outil, la langue de
Windows, la clé **publique** et le certificat fabricant de la puce TPM, et la réponse à un défi
cryptographique. Rien d'autre. Détails dans le [README](README.md#ce-qui-est-envoyé-ce-qui-est-gardé) et la
[politique de confidentialité](https://lastban.com/fr/privacy.html).
