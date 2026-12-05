//go:build windows

// Everything that talks to the TPM chip lives in this file and in nvchain_windows.go.
//
// The tool only uses the official Windows interfaces for the TPM:
//   - tbs.dll    (TPM Base Services)          : is there a TPM, which version, is it enabled?
//   - ncrypt.dll (Microsoft Platform Crypto Provider): read the chip's PUBLIC endorsement key (EK),
//                                                       create/delete the "lastban-ak" key
//   - crypt32.dll                             : read the EK certificates Windows already stored
// and Google's open-source go-attestation library (github.com/google/go-attestation) for the
// attestation protocol itself. No driver, no kernel access, no administrator rights.
//
// Vocabulary:
//   EK (Endorsement Key)  : a key burned into the chip at the factory, with a certificate signed by the
//                           manufacturer (Intel, AMD, Infineon...). It identifies the chip, it cannot be
//                           changed or copied, and its private half never leaves the chip.
//   AK (Attestation Key)  : a key the chip creates on demand to sign statements. Lastban checks that the
//                           AK lives in the same chip as the EK.

package main

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/google/go-attestation/attest"
	"golang.org/x/sys/windows"
)

// Windows error codes we translate into clear messages for the player (tbs.h, winerror.h).
const (
	tbsSuccess              = 0x0
	tbsEServiceNotRunning   = 0x80284008
	tbsEServiceDisabled     = 0x80284010
	tbsEAccessDenied        = 0x80284012
	tbsETPMNotFound         = 0x8028400F
	tbsEDeactivated         = 0x80284016
	tbsEServiceStartPending = 0x8028400B
	tpmEDisabled            = 0x80280007
	tpmEDeactivated         = 0x80280006
	eAccessDenied           = 0x80070005
	ntePerm                 = 0x80090010
)

var (
	modTbs            = windows.NewLazySystemDLL("tbs.dll")
	procGetDeviceInfo = modTbs.NewProc("Tbsi_GetDeviceInfo")
	procContextCreate = modTbs.NewProc("Tbsi_Context_Create")
	procContextClose  = modTbs.NewProc("Tbsip_Context_Close")
	modNcrypt         = windows.NewLazySystemDLL("ncrypt.dll")
	procOpenProvider  = modNcrypt.NewProc("NCryptOpenStorageProvider")
	procGetProperty   = modNcrypt.NewProc("NCryptGetProperty")
	procFreeObject    = modNcrypt.NewProc("NCryptFreeObject")
	modCrypt32        = windows.NewLazySystemDLL("crypt32.dll")
	procEnumCerts     = modCrypt32.NewProc("CertEnumCertificatesInStore")
	procCloseStore    = modCrypt32.NewProc("CertCloseStore")
	pcpProviderName   = "Microsoft Platform Crypto Provider"
)

type tbsDeviceInfo struct {
	StructVersion             uint32
	TPMVersion                uint32 // 1 = TPM 1.2, 2 = TPM 2.0
	TPMInterfaceType          uint32
	TPMImplementationRevision uint32
}

type tbsContextParams2 struct {
	Version uint32 // TBS_CONTEXT_VERSION_TWO = 2
	Flags   uint32 // bit1 includeTpm12, bit2 includeTpm20
}

// session keeps the TPM open for the duration of one check.
type session struct {
	akFile string
	tpm    *attest.TPM
	ak     *attest.AK
}

func newSession(akFile string) *session { return &session{akFile: akFile} }

func (s *session) close() {
	if s.ak != nil && s.tpm != nil {
		_ = s.ak.Close(s.tpm)
	}
	if s.tpm != nil {
		_ = s.tpm.Close()
	}
}

func hr(r uintptr) uint32 { return uint32(r) }

func mapTBSError(code uint32, where string) error {
	switch code {
	case tbsETPMNotFound:
		return coded("no_tpm", "%s: aucune puce TPM détectée (TBS_E_TPM_NOT_FOUND)", where)
	case tbsEDeactivated, tpmEDisabled, tpmEDeactivated:
		return coded("tpm_disabled", "%s: la puce TPM est désactivée (0x%08X)", where, code)
	case tbsEServiceDisabled, tbsEServiceNotRunning, tbsEServiceStartPending:
		return coded("tpm_disabled", "%s: le service TPM (TBS) de Windows n'est pas démarré (0x%08X)", where, code)
	case tbsEAccessDenied, eAccessDenied, ntePerm:
		return coded("access_denied", "%s: accès au TPM refusé (0x%08X)", where, code)
	default:
		return coded("tpm_error", "%s: erreur TPM 0x%08X (%s)", where, code, strings.TrimSpace(syscall.Errno(code).Error()))
	}
}

type probeResult struct {
	Present         bool   `json:"present"`
	Version         string `json:"version"` // "2.0" | "1.2"
	Manufacturer    string `json:"manufacturer"`
	ManufacturerID  string `json:"manufacturerId"` // 4-char TCG id, e.g. "INTC"
	VendorInfo      string `json:"vendorInfo"`
	FirmwareVersion string `json:"firmwareVersion"`
	HelperVersion   string `json:"helperVersion"`
}

// probe checks that a TPM 2.0 is present and enabled, before anything else, so the player gets a precise
// explanation ("turn it on in the BIOS", "TPM 1.2 is too old"...). It reads the manufacturer name and
// firmware version, which are shown on screen.
func (s *session) probe() (*probeResult, error) {
	if err := modTbs.Load(); err != nil {
		return nil, coded("no_tpm", "tbs.dll introuvable : %v", err)
	}
	var info tbsDeviceInfo
	r, _, _ := procGetDeviceInfo.Call(unsafe.Sizeof(info), uintptr(unsafe.Pointer(&info)))
	if hr(r) != tbsSuccess {
		return nil, mapTBSError(hr(r), "Tbsi_GetDeviceInfo")
	}
	if info.TPMVersion == 1 {
		return nil, coded("tpm_1_2", "TPM 1.2 détecté : TPM 2.0 requis")
	}
	if info.TPMVersion != 2 {
		return nil, coded("tpm_error", "version de TPM inconnue (%d)", info.TPMVersion)
	}
	// Opening a TBS context catches a TPM that exists but is disabled / not ready.
	params := tbsContextParams2{Version: 2, Flags: 1 << 2}
	var ctx uintptr
	r, _, _ = procContextCreate.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&ctx)))
	if hr(r) != tbsSuccess {
		return nil, mapTBSError(hr(r), "Tbsi_Context_Create")
	}
	procContextClose.Call(ctx)

	if err := s.open(); err != nil {
		return nil, err
	}
	res := &probeResult{Present: true, Version: "2.0", HelperVersion: version}
	if ti, err := s.tpm.Info(); err == nil {
		res.Manufacturer = ti.Manufacturer.String()
		res.ManufacturerID = tcgVendorID(uint32(ti.Manufacturer))
		res.VendorInfo = ti.VendorInfo
		res.FirmwareVersion = fmt.Sprintf("%d.%d", ti.FirmwareVersionMajor, ti.FirmwareVersionMinor)
	}
	return res, nil
}

func tcgVendorID(v uint32) string {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return strings.TrimRight(string(b), "\x00 ")
}

func (s *session) open() error {
	if s.tpm != nil {
		return nil
	}
	t, err := attest.OpenTPM(nil)
	if err != nil {
		if errors.Is(err, attest.ErrTPMNotAvailable) {
			return coded("no_tpm", "aucune puce TPM 2.0 utilisable : %v", err)
		}
		msg := err.Error()
		if strings.Contains(msg, "80090010") || strings.Contains(msg, "80070005") || strings.Contains(strings.ToLower(msg), "access") {
			return coded("access_denied", "accès au TPM refusé : %v", err)
		}
		return coded("tpm_error", "ouverture du TPM impossible : %v", err)
	}
	s.tpm = t
	return nil
}

type ekResult struct {
	// PKIX (SubjectPublicKeyInfo) DER of the EK public key, base64.
	Public string `json:"public"`
	// DER EK certificate, base64, when available on this machine (TPM NV or Windows EK cert store).
	Certificate string `json:"certificate,omitempty"`
	// Vendor URL to download the certificate from when it is not stored locally (Intel PTT, AMD fTPM).
	CertificateURL string `json:"certificateUrl,omitempty"`
	// Where the certificate came from: "nv" | "windows-store" | "url" | "none".
	Source string `json:"source"`
	// Intermediate CA certificates stored in the TPM (EK chain NV indices), DER base64. Untrusted hints:
	// the server only uses them as intermediates towards its own bundled roots.
	Chain        []string `json:"chain,omitempty"`
	Manufacturer string   `json:"manufacturer,omitempty"`
}

// ek reads the chip's PUBLIC endorsement key and looks for its manufacturer certificate, which proves to
// Lastban that this is a real chip made by a real manufacturer (and not a software emulator).
// Nothing is downloaded by the tool: when the certificate is not on the PC, only the manufacturer's
// download address is sent, and the Lastban server fetches it.
func (s *session) ek() (*ekResult, error) {
	if err := s.open(); err != nil {
		return nil, err
	}
	manufacturer := ""
	if ti, err := s.tpm.Info(); err == nil {
		manufacturer = ti.Manufacturer.String()
	}

	// The PCP's RSA EK is the key TPM2_ActivateCredential will use: it is the authoritative EK.
	pub, err := pcpEKPub()
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, coded("tpm_error", "encodage de la clé EK : %v", err)
	}
	out := &ekResult{Public: base64.StdEncoding.EncodeToString(der), Manufacturer: manufacturer, Source: "none"}

	// Certificate lookup, in order: go-attestation (PCP NV store), raw NV index, Windows EK store
	// (certificates Windows downloaded itself), then the vendor URL for the server to fetch.
	var cert *x509.Certificate
	if eks, err := s.tpm.EKs(); err == nil {
		for _, ek := range eks {
			if p, ok := ek.Public.(*rsa.PublicKey); ok && p.Equal(pub) && ek.Certificate != nil {
				cert, out.Source = ek.Certificate, "nv"
				break
			}
		}
	}
	if cert == nil {
		if c := readNVEKCert(pub); c != nil {
			cert, out.Source = c, "nv"
		}
	}
	if cert == nil {
		if c := windowsStoreCert(pub); c != nil {
			cert, out.Source = c, "windows-store"
		}
	}
	if cert != nil {
		out.Certificate = base64.StdEncoding.EncodeToString(cert.Raw)
	} else if u := vendorEKURL(pub, manufacturer); u != "" {
		out.CertificateURL, out.Source = u, "url"
	}
	for _, c := range readNVChain() {
		out.Chain = append(out.Chain, base64.StdEncoding.EncodeToString(c))
	}
	return out, nil
}

// vendorEKURL computes where Intel or AMD publish the certificate of this chip (not fetched here).
// It mirrors go-attestation's URL derivation (Intel EK online provisioning, AMD fTPM AIA).
func vendorEKURL(pub *rsa.PublicKey, manufacturer string) string {
	switch manufacturer {
	case "Intel":
		h := sha256.New()
		h.Write(pub.N.Bytes())
		h.Write([]byte{0x1, 0x00, 0x01})
		return "https://ekop.intel.com/ekcertservice/" + url.QueryEscape(base64.URLEncoding.EncodeToString(h.Sum(nil)))
	case "AMD":
		h := sha256.New()
		h.Write([]byte{0x00, 0x00, 0x22, 0x22})
		e := make([]byte, 4)
		binary.BigEndian.PutUint32(e, uint32(pub.E))
		h.Write(e)
		h.Write(pub.N.Bytes())
		return "https://ftpm.amd.com/pki/aia/" + url.QueryEscape(fmt.Sprintf("%X", h.Sum(nil)[0:16]))
	}
	return ""
}

func openProvider() (uintptr, error) {
	if err := modNcrypt.Load(); err != nil {
		return 0, coded("no_tpm", "ncrypt.dll : %v", err)
	}
	name, _ := windows.UTF16PtrFromString(pcpProviderName)
	var h uintptr
	r, _, _ := procOpenProvider.Call(uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(name)), 0)
	if hr(r) != 0 {
		return 0, mapTBSError(hr(r), "NCryptOpenStorageProvider")
	}
	return h, nil
}

func getProperty(h uintptr, prop string) ([]byte, uint32) {
	p, _ := windows.UTF16PtrFromString(prop)
	var size uint32
	r, _, _ := procGetProperty.Call(h, uintptr(unsafe.Pointer(p)), 0, 0, uintptr(unsafe.Pointer(&size)), 0)
	if hr(r) != 0 {
		return nil, hr(r)
	}
	if size == 0 || size > 1<<20 {
		return nil, 0x80090029 // NTE_NOT_SUPPORTED
	}
	buf := make([]byte, size)
	r, _, _ = procGetProperty.Call(h, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&size)), 0)
	if hr(r) != 0 {
		return nil, hr(r)
	}
	return buf[:size], 0
}

// pcpEKPub reads the public EK as Windows exposes it (PCP_EKPUB). Public data only.
func pcpEKPub() (*rsa.PublicKey, error) {
	h, err := openProvider()
	if err != nil {
		return nil, err
	}
	defer procFreeObject.Call(h)
	blob, code := getProperty(h, "PCP_EKPUB")
	if code != 0 {
		return nil, mapTBSError(code, "PCP_EKPUB")
	}
	return decodeBcryptRSABlob(blob)
}

// decodeBcryptRSABlob parses a BCRYPT_RSAKEY_BLOB (public).
func decodeBcryptRSABlob(b []byte) (*rsa.PublicKey, error) {
	if len(b) < 24 || binary.LittleEndian.Uint32(b[0:4]) != 0x31415352 { // "RSA1"
		return nil, coded("tpm_error", "blob EK invalide")
	}
	expLen := binary.LittleEndian.Uint32(b[8:12])
	modLen := binary.LittleEndian.Uint32(b[12:16])
	if expLen == 0 || expLen > 8 || uint64(24)+uint64(expLen)+uint64(modLen) > uint64(len(b)) {
		return nil, coded("tpm_error", "blob EK tronqué")
	}
	exp := new(big.Int).SetBytes(b[24 : 24+expLen])
	mod := new(big.Int).SetBytes(b[24+expLen : 24+expLen+modLen])
	return &rsa.PublicKey{N: mod, E: int(exp.Int64())}, nil
}

// windowsStoreCert looks into the certificate stores the PCP exposes, including the one where Windows
// caches EK certificates it downloaded itself from the vendor (PCP_EKCERT, PCP_RSA_EKCERT). Returns the
// first certificate whose public key equals the EK, or nil.
func windowsStoreCert(ek *rsa.PublicKey) *x509.Certificate {
	h, err := openProvider()
	if err != nil {
		return nil
	}
	defer procFreeObject.Call(h)
	for _, prop := range []string{"PCP_RSA_EKNVCERT", "PCP_EKNVCERT", "PCP_RSA_EKCERT", "PCP_EKCERT"} {
		for _, der := range storeCerts(h, prop) {
			c, err := attest.ParseEKCertificate(der)
			if err != nil {
				continue
			}
			if p, ok := c.PublicKey.(*rsa.PublicKey); ok && p.Equal(ek) {
				return c
			}
		}
	}
	return nil
}

func storeCerts(h uintptr, prop string) [][]byte {
	p, _ := windows.UTF16PtrFromString(prop)
	var store uintptr
	var size uint32
	r, _, _ := procGetProperty.Call(h, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&store)), unsafe.Sizeof(store), uintptr(unsafe.Pointer(&size)), 0)
	if hr(r) != 0 || store == 0 {
		return nil
	}
	defer procCloseStore.Call(store, 0)
	var out [][]byte
	var ctx uintptr
	for i := 0; i < 64; i++ {
		ctx, _, _ = procEnumCerts.Call(store, ctx)
		if ctx == 0 {
			break
		}
		// ctx points to memory owned by crypt32 (not the Go heap).
		cc := *(**windows.CertContext)(unsafe.Pointer(&ctx))
		if cc.Length == 0 || cc.Length > 64*1024 {
			continue
		}
		der := make([]byte, cc.Length)
		copy(der, unsafe.Slice(cc.EncodedCert, cc.Length))
		out = append(out, der)
	}
	return out
}

// akKeyName is the name of the only thing this tool creates in the TPM: one attestation key, per Windows
// user, reused for later checks. "--cleanup" deletes it.
const akKeyName = "lastban-ak"

var (
	procOpenKey   = modNcrypt.NewProc("NCryptOpenKey")
	procDeleteKey = modNcrypt.NewProc("NCryptDeleteKey")
)

// deletePCPKey removes a persisted PCP key by name if it exists (errors ignored).
func deletePCPKey(name string) {
	h, err := openProvider()
	if err != nil {
		return
	}
	defer procFreeObject.Call(h)
	n, _ := windows.UTF16PtrFromString(name)
	var key uintptr
	if r, _, _ := procOpenKey.Call(h, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(n)), 0, 0); r != 0 {
		return
	}
	if r, _, _ := procDeleteKey.Call(key, 0); r != 0 { // NCryptDeleteKey frees the handle on success only
		procFreeObject.Call(key)
	}
}

type akResult struct {
	TPMVersion        string `json:"tpmVersion"`
	Public            string `json:"public"`
	CreateData        string `json:"createData"`
	CreateAttestation string `json:"createAttestation"`
	CreateSignature   string `json:"createSignature"`
	Reused            bool   `json:"reused"`
}

// attestationKey loads the existing "lastban-ak" key, or creates it the first time, and returns its PUBLIC
// parameters. The private key is generated inside the TPM and cannot be exported.
func (s *session) attestationKey() (*akResult, error) {
	if err := s.open(); err != nil {
		return nil, err
	}
	reused := true
	if s.ak == nil {
		reused = false
		if s.akFile != "" {
			if blob, err := os.ReadFile(s.akFile); err == nil && len(blob) > 0 && len(blob) < 64*1024 {
				if ak, err := s.tpm.LoadAK(blob); err == nil {
					s.ak, reused = ak, true
				}
			}
		}
		if s.ak == nil {
			// Fixed PCP key name: a lost/corrupted reference blob must not leak a new TPM key each time.
			deletePCPKey(akKeyName)
			ak, err := s.tpm.NewAK(&attest.AKConfig{Name: akKeyName})
			if err != nil {
				msg := err.Error()
				if strings.Contains(msg, "80090010") || strings.Contains(msg, "80070005") {
					return nil, coded("access_denied", "création de la clé d'attestation refusée : %v", err)
				}
				return nil, coded("tpm_error", "création de la clé d'attestation : %v", err)
			}
			s.ak = ak
			if s.akFile != "" {
				if blob, err := ak.Marshal(); err == nil {
					_ = os.MkdirAll(filepath.Dir(s.akFile), 0o700)
					tmp := s.akFile + ".tmp"
					if os.WriteFile(tmp, blob, 0o600) == nil {
						_ = os.Rename(tmp, s.akFile)
					}
				}
			}
		}
	}
	p := s.ak.AttestationParameters()
	return &akResult{
		TPMVersion:        "2.0",
		Public:            base64.StdEncoding.EncodeToString(p.Public),
		CreateData:        base64.StdEncoding.EncodeToString(p.CreateData),
		CreateAttestation: base64.StdEncoding.EncodeToString(p.CreateAttestation),
		CreateSignature:   base64.StdEncoding.EncodeToString(p.CreateSignature),
		Reused:            reused,
	}, nil
}

type activateResult struct {
	Secret string `json:"secret"`
}

type solveResult struct {
	// "activate-credential" (TPM2_ActivateCredential via the PCP) or "ek-decryption" (fallback).
	Method string `json:"method"`
	// activate-credential: the recovered secret.
	Secret string `json:"secret,omitempty"`
	// ek-decryption: TPM2_Certify of the AK by the HMAC key imported under the EK.
	CreateAttestation string `json:"createAttestation,omitempty"`
	CreateSignature   string `json:"createSignature,omitempty"`
	// Why ActivateCredential was not used (diagnostic only).
	ActivateError string `json:"activateError,omitempty"`
}

// solve answers the server challenge. TPM2_ActivateCredential is tried first; on some Windows/PCP
// combinations it fails (observed on Intel PTT ADL / Windows 11: TPM_RC_VALUE from the PCP, and the raw
// command is blocked by TBS for standard users), so we fall back to the EK decryption challenge, which
// proves the same thing (the AK lives in the TPM that owns the EK) with commands a standard user may run.
func (s *session) solve(req request) (*solveResult, error) {
	if s.ak == nil {
		return nil, coded("bad_request", "appeler \"ak\" avant \"solve\"")
	}
	res := &solveResult{}
	if req.Credential != "" && req.Secret != "" {
		a, err := s.activate(req.Credential, req.Secret)
		if err == nil {
			res.Method, res.Secret = "activate-credential", a.Secret
			return res, nil
		}
		res.ActivateError = err.Error()
	}
	if req.ObjectPublic == "" || req.Duplicate == "" || req.InSymSeed == "" {
		if res.ActivateError != "" {
			return nil, coded("activation_failed", "%s", res.ActivateError)
		}
		return nil, coded("bad_request", "défi incomplet")
	}
	var ch attest.DecryptionEkChallenge
	var err error
	for _, f := range []struct {
		v   string
		dst *[]byte
	}{{req.ObjectPublic, &ch.ObjectPublic}, {req.Duplicate, &ch.Duplicate}, {req.InSymSeed, &ch.InSymSeed}} {
		if *f.dst, err = base64.StdEncoding.DecodeString(f.v); err != nil || len(*f.dst) == 0 || len(*f.dst) > 4096 {
			return nil, coded("bad_request", "défi invalide")
		}
	}
	pub, err := pcpEKPub()
	if err != nil {
		return nil, err
	}
	cp, err := s.ak.CertifyWithDecryptionEk(s.tpm, &attest.EK{Public: pub}, ch)
	if err != nil {
		return nil, coded("activation_failed", "preuve de possession de l'EK impossible : %v (ActivateCredential : %s)", err, res.ActivateError)
	}
	res.Method = "ek-decryption"
	res.CreateAttestation = base64.StdEncoding.EncodeToString(cp.CreateAttestation)
	res.CreateSignature = base64.StdEncoding.EncodeToString(cp.CreateSignature)
	return res, nil
}

// activate asks the TPM to decrypt the server's challenge (TPM2_ActivateCredential). The TPM only does it
// if the AK and the EK are in the same chip: a spoofer or an emulator cannot fake this.
func (s *session) activate(credB64, secretB64 string) (*activateResult, error) {
	if s.ak == nil {
		return nil, coded("bad_request", "appeler \"ak\" avant \"activate\"")
	}
	cred, err1 := base64.StdEncoding.DecodeString(credB64)
	sec, err2 := base64.StdEncoding.DecodeString(secretB64)
	if err1 != nil || err2 != nil || len(cred) == 0 || len(sec) == 0 || len(cred) > 4096 || len(sec) > 4096 {
		return nil, coded("bad_request", "défi invalide")
	}
	out, err := s.ak.ActivateCredential(s.tpm, attest.EncryptedCredential{Credential: cred, Secret: sec})
	if err != nil {
		return nil, coded("activation_failed", "TPM2_ActivateCredential a échoué : %v", err)
	}
	return &activateResult{Secret: base64.StdEncoding.EncodeToString(out)}, nil
}
