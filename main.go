//go:build windows

// Lastban-Verification.exe
//
// This is the small program a player runs ONCE, when a game server (Rust, Garry's Mod, CS2, Unturned...) protected by Lastban asks for it.
// It proves to the Lastban server that this PC has a real TPM 2.0 chip (the security chip built into
// almost every PC since ~2016), then exits.
//
// WHAT IT DOES, step by step (see check() below):
//  1. Asks for the 6-character code shown by the game server (links this check to your connection).
//     The window is gui_windows.go + ui.html; console_windows.go is the text version.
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
//   - It does not send your IP, hardware list, username or PC name: only the values listed in check().
//   - It never sees or sends any private key: private keys never leave the TPM chip (that is the point of a TPM).
//
// WHAT IT LEAVES ON YOUR PC (so the next check is instant):
//   - %LOCALAPPDATA%\Lastban\ak.blob   : a reference to the attestation key (not usable outside your TPM).
//   - %LOCALAPPDATA%\\Lastban\\webview : the cache of the window (Microsoft Edge WebView2).
//   - the TPM key "lastban-ak" in the Windows "Microsoft Platform Crypto Provider".
//     Run "Lastban-Verification.exe --cleanup" to delete both.
//
// The network address is fixed at build time (see build.ps1 and .github/workflows/release.yml) and must be
// HTTPS: the tool talks to the Lastban server and nothing else.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const version = "0.2.2"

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

// The code shown by the game server: 6 characters, no easily confused ones (no I, O, 0, 1).
var codeRe = regexp.MustCompile(`^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{6}$`)

func main() {
	server := flag.String("server", defaultServer, "Lastban server address")
	code := flag.String("code", "", "code shown by the game server (asked if missing)")
	noPause := flag.Bool("no-pause", false, "do not wait for Enter at the end (console mode)")
	cleanup := flag.Bool("cleanup", false, "delete everything this tool left on the PC, then exit")
	console := flag.Bool("console", false, "use the text console instead of the window")
	flag.Parse()

	// The window (gui_windows.go) is the normal way. The text console is used for --cleanup, with
	// --console, or if this PC cannot show the window (Microsoft Edge WebView2 missing).
	if !*cleanup && !*console && runWindow(*server, *code) {
		return
	}
	openConsole()
	fmt.Println()
	fmt.Println("  ==============================================")
	fmt.Println("     LASTBAN - " + tr("Vérification du PC", "PC check") + "  (v" + version + ")")
	fmt.Println("  ==============================================")
	fmt.Println()
	var ok bool
	if *cleanup {
		ok = runCleanup()
	} else {
		ok = runConsole(*server, *code)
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

// normCode cleans what the player typed: upper case, no spaces or dashes.
func normCode(c string) string {
	return strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(c)))
}

// progress receives the steps of the check, to show them in the window or the console.
type progress interface {
	step(n int, msg string) // step n (1 to 3) starts
	done(n int, msg string) // step n succeeded
}

// outcome is the end result shown to the player.
type outcome struct {
	Kind   string   `json:"kind"`   // ok | banned | rejected | tpm | error
	Title  string   `json:"title"`  // one short sentence
	Lines  []string `json:"lines"`  // explanations, one per line
	Reason string   `json:"reason"` // ban reason (banned)
	Ends   string   `json:"ends"`   // ban end, or "permanent" (banned)
	Ref    string   `json:"ref"`    // PC reference to give the staff (banned, rejected)
	Retry  bool     `json:"retry"`  // the player can simply try again
}

func failed(title string, lines ...string) outcome {
	return outcome{Kind: "error", Title: title, Lines: lines, Retry: true}
}

// check performs the whole verification. It returns Kind "ok" only if the Lastban server accepted this PC.
func check(server, code string, p progress) outcome {
	// Refuse any unencrypted address (except the developer's own machine): the check must not be
	// redirectable to a fake server on the network.
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLocal(u.Hostname()))) {
		return failed(tr("Adresse du serveur Lastban invalide (HTTPS obligatoire).", "Invalid Lastban server address (HTTPS required)."))
	}
	server = strings.TrimRight(server, "/")

	// Step 1: the code shown by the game server.
	code = normCode(code)
	if !codeRe.MatchString(code) {
		return failed(tr("Le code fait 6 caractères (lettres et chiffres), comme affiché par le serveur de jeu.",
			"The code is 6 characters (letters and digits), as shown by the game server."))
	}

	s := newSession(akPath())
	defer s.close()

	// Step 2 and 3: find the TPM, read its public key and certificate, prepare the attestation key.
	p.step(1, tr("Recherche de la puce TPM", "Looking for the TPM chip"))
	if _, err := s.probe(); err != nil {
		return explainTPM(err)
	}
	ek, err := s.ek()
	if err != nil {
		return explainTPM(err)
	}
	ak, err := s.attestationKey()
	if err != nil {
		return explainTPM(err)
	}
	p.done(1, tr("Puce TPM 2.0 trouvée (", "TPM 2.0 chip found (")+orUnknown(ek.Manufacturer)+")")

	// Step 4: send the PUBLIC data to Lastban. This is EVERYTHING the tool sends at this step:
	//   - code        : the 6 characters from the game server
	//   - toolVersion : this program's version
	//   - lang        : "fr" or "en" (Windows display language), so the server answers in your language
	//   - ek          : the TPM's public key, its manufacturer certificate (or where to download it),
	//                   the manufacturer's intermediate certificates, and the manufacturer name
	//   - ak          : the public part of the attestation key and the TPM's signed description of it
	// The Lastban server only stores a keyed hash (fingerprint) of the EK, never the key itself.
	p.step(2, tr("Envoi au serveur Lastban", "Contacting the Lastban server"))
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
	if msg := post(server+"/v1/verify/challenge", body, &ch); msg != "" {
		return failed(msg)
	}
	p.done(2, tr("Serveur Lastban joint", "Lastban server reached"))

	// Step 5: the challenge is encrypted for THIS TPM. Only the genuine chip that owns the EK can open it.
	p.step(3, tr("Preuve cryptographique par la puce", "Cryptographic proof by the chip"))
	sol, err := s.solve(request{Credential: ch.Credential, Secret: ch.Secret, ObjectPublic: ch.ObjectPublic, Duplicate: ch.Duplicate, InSymSeed: ch.InSymSeed})
	if err != nil {
		return failed(tr("La puce n'a pas pu répondre au défi.", "The chip could not answer the challenge."), err.Error())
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
	msg := post(server+"/v1/verify/complete", done, &res)
	switch res.Status {
	case "ok":
		p.done(3, tr("La puce a prouvé qu'elle est authentique", "The chip proved it is genuine"))
		return outcome{Kind: "ok", Title: res.Message}
	case "banned":
		o := outcome{Kind: "banned", Title: res.Message, Ref: res.DeviceRef}
		if res.Ban != nil {
			o.Reason = res.Ban.Reason
			if res.Ban.ExpiresAt != nil {
				o.Ends = res.Ban.ExpiresAt.Local().Format("02/01/2006 15:04")
			} else {
				o.Ends = tr("définitif", "permanent")
			}
		}
		return o
	case "rejected":
		return outcome{Kind: "rejected", Title: res.Message, Ref: res.DeviceRef}
	}
	if msg == "" {
		msg = tr("Réponse inattendue du serveur.", "Unexpected answer from the server.")
	}
	return failed(msg)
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

// post sends JSON to the Lastban server (and only to it) and decodes the answer into out.
// It returns "" on success, or a message for the player (already written by the server when it has one).
// A refusal (banned/rejected) also returns "": the caller reads it from out.
func post(u string, body, out any) string {
	b, _ := json.Marshal(body)
	c := &http.Client{Timeout: 30 * time.Second, Transport: ipv4First}
	resp, err := c.Post(u, "application/json", bytes.NewReader(b))
	if err != nil {
		return tr("Impossible de joindre le serveur Lastban. Vérifie ta connexion internet et réessaie.",
			"Can't reach the Lastban server. Check your internet connection and try again.")
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // never read more than 1 MB
	_ = json.Unmarshal(data, out)                           // decoded even for a refusal (banned/rejected)
	if resp.StatusCode == http.StatusOK {
		return ""
	}
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Status  string `json:"status"`
	}
	_ = json.Unmarshal(data, &e)
	if e.Status == "banned" || e.Status == "rejected" {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf(tr("Erreur du serveur Lastban (HTTP %d).", "Lastban server error (HTTP %d)."), resp.StatusCode)
}

// explainTPM turns TPM errors into instructions a player can follow.
func explainTPM(err error) outcome {
	o := outcome{Kind: "tpm", Retry: true}
	switch errorCode(err) {
	case "no_tpm", "tpm_disabled":
		o.Title = tr("Aucune puce TPM 2.0 active sur ce PC.", "No active TPM 2.0 chip on this PC.")
		o.Lines = []string{
			tr("Elle est présente sur presque tous les PC récents mais parfois désactivée.",
				"Almost every recent PC has one, but it is sometimes turned off."),
			tr("Active-la dans le BIOS : « Intel PTT » (processeur Intel) ou « AMD fTPM » (processeur AMD), souvent dans l'onglet Sécurité ou Avancé.",
				"Turn it on in the BIOS: \"Intel PTT\" (Intel CPU) or \"AMD fTPM\" (AMD CPU), usually under Security or Advanced."),
			tr("Puis relance cet outil.", "Then run this tool again."),
		}
	case "tpm_1_2":
		o.Title = tr("Ce PC a une ancienne puce TPM 1.2 : TPM 2.0 requise.", "This PC has an old TPM 1.2 chip: TPM 2.0 is required.")
		o.Retry = false
	case "access_denied":
		o.Title = tr("Windows a refusé l'accès à la puce TPM.", "Windows denied access to the TPM.")
		o.Lines = []string{tr("Redémarre le PC puis relance l'outil.", "Restart the PC, then run the tool again.")}
	default:
		o.Title = tr("Erreur de la puce TPM.", "TPM error.")
		o.Lines = []string{err.Error()}
	}
	return o
}

// ipv4First: the game server sees the player's IPv4 address, so the tool must reach Lastban over IPv4 too
// (otherwise a box with IPv6 makes the two addresses differ and the check is refused). IPv6 only if IPv4 fails.
var ipv4First = &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	TLSHandshakeTimeout: 15 * time.Second,
	DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		d := &net.Dialer{Timeout: 10 * time.Second}
		c, err := d.DialContext(ctx, "tcp4", addr)
		if err == nil {
			return c, nil
		}
		return d.DialContext(ctx, "tcp6", addr)
	},
}
