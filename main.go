//go:build windows

// Lastban-Verification.exe
//
// This is the small program a player runs ONCE, when a FiveM server protected by Lastban asks for it.
// It proves to the Lastban server that this PC has a real TPM 2.0 chip (the security chip built into
// almost every PC since ~2016), then exits.
//
// WHAT IT DOES, step by step (see run() below):
//  1. Asks for the 6-character code shown in FiveM (links this check to your FiveM connection).
//  2. Reads the PUBLIC key of your TPM chip ("EK") and its manufacturer certificate.
//  3. Creates (or reuses) an "attestation key" inside the TPM, named "lastban-ak".
//  4. Sends those PUBLIC keys to the Lastban server, which replies with a cryptographic challenge.
//  5. The TPM solves the challenge. Only the real chip can: this is what stops spoofers and fake chips.
//  6. Sends the answer back, shows the result, and exits.
//
// WHAT IT DOES NOT DO:
//   - It does not install anything, does not run in the background, does not start with Windows.
//   - It does not need administrator rights.
//   - It does not read your files, your games, your browser, your Discord, or anything else.
//   - It does not send your IP, hardware list, username or PC name: only the values listed in run().
//   - It never sees or sends any private key: private keys never leave the TPM chip (that is the point of a TPM).
//
// WHAT IT LEAVES ON YOUR PC (so the next check is instant):
//   - %LOCALAPPDATA%\Lastban\ak.blob   : a reference to the attestation key (not usable outside your TPM).
//   - the TPM key "lastban-ak" in the Windows "Microsoft Platform Crypto Provider".
//     Run "Lastban-Verification.exe --cleanup" to delete both.
//
// The network address is fixed at build time (see build.ps1 and .github/workflows/release.yml) and must be
// HTTPS: the tool talks to the Lastban server and nothing else.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const version = "0.1.0"

// defaultServer is replaced when the official release is built:
//
//	-ldflags "-X main.defaultServer=https://lastban.com"
//
// The local address below is only used by developers.
var defaultServer = "http://127.0.0.1:8790"

// request holds the challenge received from the Lastban server, passed to solve() in tpm_windows.go.
// Every field is opaque cryptographic data (base64) that only this PC's TPM can decrypt.
type request struct {
	Credential   string
	Secret       string
	ObjectPublic string
	Duplicate    string
	InSymSeed    string
}

// codedError carries a short error code ("no_tpm", "tpm_disabled"...) so we can show the player a clear
// explanation instead of a raw Windows error number.
type codedError struct {
	code string
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }
func (e *codedError) Unwrap() error { return e.err }

func coded(code string, format string, a ...any) error {
	return &codedError{code: code, err: fmt.Errorf(format, a...)}
}

func errorCode(err error) string {
	var ce *codedError
	if errors.As(err, &ce) {
		return ce.code
	}
	return "tpm_error"
}

// The code shown in FiveM: 6 characters, no easily confused ones (no I, O, 0, 1).
var codeRe = regexp.MustCompile(`^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{6}$`)

func main() {
	server := flag.String("server", defaultServer, "Lastban server address")
	code := flag.String("code", "", "code shown in FiveM (asked if missing)")
	noPause := flag.Bool("no-pause", false, "do not wait for Enter at the end")
	cleanup := flag.Bool("cleanup", false, "delete everything this tool left on the PC, then exit")
	flag.Parse()

	fmt.Println()
	fmt.Println("  ==============================================")
	fmt.Println("     LASTBAN - " + tr("Vérification du PC", "PC check") + "  (v" + version + ")")
	fmt.Println("  ==============================================")
	fmt.Println()
	var ok bool
	if *cleanup {
		ok = runCleanup()
	} else {
		ok = run(*server, *code)
	}
	if !*noPause {
		fmt.Println()
		fmt.Print("  " + tr("Appuie sur Entrée pour fermer...", "Press Enter to close..."))
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	if !ok {
		os.Exit(1)
	}
}

// run performs the whole check. It returns true only if the Lastban server accepted this PC.
func run(server, code string) bool {
	// Refuse any unencrypted address (except the developer's own machine): the check must not be
	// redirectable to a fake server on the network.
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
		say("✗", tr("Adresse du serveur Lastban invalide (HTTPS obligatoire).", "Invalid Lastban server address (HTTPS required)."))
		return false
	}
	server = strings.TrimRight(server, "/")

	// Step 1: the code shown in FiveM.
	in := bufio.NewReader(os.Stdin)
	for tries := 0; ; tries++ {
		code = strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(code)))
		if codeRe.MatchString(code) {
			break
		}
		if tries > 0 {
			say("✗", tr("Le code fait 6 caractères (lettres et chiffres), comme affiché dans FiveM.",
				"The code is 6 characters (letters and digits), as shown in FiveM."))
		}
		fmt.Print("  " + tr("Entre le code affiché dans FiveM : ", "Enter the code shown in FiveM: "))
		line, err := in.ReadString('\n')
		if err != nil {
			return false
		}
		code = line
	}

	s := newSession(akPath())
	defer s.close()

	// Step 2 and 3: find the TPM, read its public key and certificate, prepare the attestation key.
	step(tr("Recherche de la puce TPM...", "Looking for the TPM chip..."))
	if _, err := s.probe(); err != nil {
		explainTPM(err)
		return false
	}
	ek, err := s.ek()
	if err != nil {
		explainTPM(err)
		return false
	}
	ak, err := s.attestationKey()
	if err != nil {
		explainTPM(err)
		return false
	}
	say("✓", tr("Puce TPM 2.0 trouvée (", "TPM 2.0 chip found (")+orUnknown(ek.Manufacturer)+").")

	// Step 4: send the PUBLIC data to Lastban. This is EVERYTHING the tool sends at this step:
	//   - code        : the 6 characters from FiveM
	//   - toolVersion : this program's version
	//   - lang        : "fr" or "en" (Windows display language), so the server answers in your language
	//   - ek          : the TPM's public key, its manufacturer certificate (or where to download it),
	//                   the manufacturer's intermediate certificates, and the manufacturer name
	//   - ak          : the public part of the attestation key and the TPM's signed description of it
	// The Lastban server only stores a keyed hash (fingerprint) of the EK, never the key itself.
	step(tr("Envoi au serveur Lastban...", "Contacting the Lastban server..."))
	var ch struct {
		ChallengeID  string `json:"challengeId"`
		Credential   string `json:"credential"`
		Secret       string `json:"secret"`
		ObjectPublic string `json:"objectPublic"`
		Duplicate    string `json:"duplicate"`
		InSymSeed    string `json:"inSymSeed"`
		ServerName   string `json:"serverName"`
	}
	body := map[string]any{"code": code, "toolVersion": version, "lang": tr("fr", "en"), "ek": ek, "ak": ak}
	if !post(server+"/v1/verify/challenge", body, &ch) {
		return false
	}

	// Step 5: the challenge is encrypted for THIS TPM. Only the genuine chip that owns the EK can open it.
	step(tr("Preuve cryptographique par la puce...", "Cryptographic proof by the chip..."))
	sol, err := s.solve(request{Credential: ch.Credential, Secret: ch.Secret, ObjectPublic: ch.ObjectPublic, Duplicate: ch.Duplicate, InSymSeed: ch.InSymSeed})
	if err != nil {
		say("✗", tr("La puce n'a pas pu répondre au défi : ", "The chip could not answer the challenge: ")+err.Error())
		return false
	}

	// Step 6: send the answer (and nothing else) and show the result.
	var res struct {
		Status     string `json:"status"`
		Message    string `json:"message"`
		ServerName string `json:"serverName"`
		DeviceRef  string `json:"deviceRef"`
		Ban        *struct {
			Reason    string     `json:"reason"`
			ExpiresAt *time.Time `json:"expiresAt"`
		} `json:"ban"`
	}
	done := map[string]any{"challengeId": ch.ChallengeID, "method": sol.Method, "secret": sol.Secret,
		"createAttestation": sol.CreateAttestation, "createSignature": sol.CreateSignature, "activateError": sol.ActivateError,
		"lang": tr("fr", "en")}
	okHTTP := post(server+"/v1/verify/complete", done, &res)
	fmt.Println()
	switch res.Status {
	case "ok":
		say("✓", res.Message)
		return true
	case "banned":
		say("✗", res.Message)
		if res.Ban != nil {
			fmt.Println("      " + tr("Motif : ", "Reason: ") + res.Ban.Reason)
			if res.Ban.ExpiresAt != nil {
				fmt.Println("      " + tr("Fin   : ", "Ends:   ") + res.Ban.ExpiresAt.Local().Format("02/01/2006 15:04"))
			} else {
				fmt.Println("      " + tr("Durée : définitif", "Length: permanent"))
			}
		}
		fmt.Println("      " + tr("Référence de ton PC : ", "Your PC reference: ") + res.DeviceRef +
			tr(" (à donner au staff pour contester)", " (give it to the staff to appeal)"))
	case "rejected":
		say("✗", res.Message)
		fmt.Println("      " + tr("Référence de ton PC : ", "Your PC reference: ") + res.DeviceRef)
	default:
		if okHTTP {
			say("✗", tr("Réponse inattendue du serveur.", "Unexpected answer from the server."))
		}
	}
	return false
}

// runCleanup removes everything the tool created on this PC: the reference file and the TPM key.
// The next check will simply create them again.
func runCleanup() bool {
	deletePCPKey(akKeyName)
	if p := akPath(); p != "" {
		_ = os.RemoveAll(filepath.Dir(p))
	}
	say("✓", tr("Clé Lastban supprimée de la puce TPM et fichier %LOCALAPPDATA%\\Lastban effacé.",
		"Lastban key removed from the TPM and %LOCALAPPDATA%\\Lastban deleted."))
	return true
}

func isLocal(h string) bool { return h == "127.0.0.1" || h == "localhost" || h == "::1" }

// akPath is where the reference to the attestation key is kept: %LOCALAPPDATA%\Lastban\ak.blob.
// This file is useless on any other PC: the key it refers to lives inside this PC's TPM.
func akPath() string {
	dir, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Lastban", "ak.blob")
}

func orUnknown(s string) string {
	if s == "" {
		return tr("fabricant inconnu", "unknown manufacturer")
	}
	return s
}

func step(msg string)      { fmt.Println("  … " + msg) }
func say(mark, msg string) { fmt.Println("  " + mark + " " + msg) }

// post sends JSON to the Lastban server (and only to it) and decodes the answer into out.
// On error it shows the server's message, which is already written for the player.
func post(u string, body, out any) bool {
	b, _ := json.Marshal(body)
	c := &http.Client{Timeout: 30 * time.Second}
	resp, err := c.Post(u, "application/json", bytes.NewReader(b))
	if err != nil {
		say("✗", tr("Impossible de joindre le serveur Lastban. Vérifie ta connexion internet et réessaie.",
			"Can't reach the Lastban server. Check your internet connection and try again."))
		return false
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // never read more than 1 MB
	_ = json.Unmarshal(data, out)                           // decoded even for a refusal (banned/rejected)
	if resp.StatusCode == http.StatusOK {
		return true
	}
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Status  string `json:"status"`
	}
	_ = json.Unmarshal(data, &e)
	if e.Status == "banned" || e.Status == "rejected" {
		return false // shown by the caller
	}
	msg := e.Message
	if msg == "" {
		msg = fmt.Sprintf(tr("Erreur du serveur Lastban (HTTP %d).", "Lastban server error (HTTP %d)."), resp.StatusCode)
	}
	say("✗", msg)
	return false
}

// explainTPM turns TPM errors into instructions a player can follow.
func explainTPM(err error) {
	switch errorCode(err) {
	case "no_tpm", "tpm_disabled":
		say("✗", tr("Aucune puce TPM 2.0 active sur ce PC.", "No active TPM 2.0 chip on this PC."))
		fmt.Println("      " + tr("Elle est présente sur presque tous les PC récents mais parfois désactivée.",
			"Almost every recent PC has one, but it is sometimes turned off."))
		fmt.Println("      " + tr("Active-la dans le BIOS : « Intel PTT » (processeur Intel) ou « AMD fTPM » (processeur AMD),",
			"Turn it on in the BIOS: \"Intel PTT\" (Intel CPU) or \"AMD fTPM\" (AMD CPU),"))
		fmt.Println("      " + tr("souvent dans l'onglet Sécurité ou Avancé. Puis relance cet outil.",
			"usually under Security or Advanced. Then run this tool again."))
	case "tpm_1_2":
		say("✗", tr("Ce PC a une ancienne puce TPM 1.2 : TPM 2.0 requise.", "This PC has an old TPM 1.2 chip: TPM 2.0 is required."))
	case "access_denied":
		say("✗", tr("Windows a refusé l'accès à la puce TPM. Redémarre le PC puis relance l'outil.",
			"Windows denied access to the TPM. Restart the PC, then run the tool again."))
	default:
		say("✗", tr("Erreur de la puce TPM : ", "TPM error: ")+err.Error())
	}
}
