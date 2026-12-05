//go:build windows

// Read-only access to the certificates the manufacturer stored inside the chip itself (NV memory).
// Nothing is ever written to the chip here.

package main

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"

	"github.com/google/go-attestation/attest"
	"github.com/google/go-tpm/legacy/tpm2"
	"github.com/google/go-tpm/tpmutil"
	"github.com/google/go-tpm/tpmutil/tbs"
)

// TCG EK Credential Profile 2.x NV indices.
const (
	nvRSAEKCert     = 0x01C00002
	nvChainFirst    = 0x01C00100 // EK certificate chain (intermediates), concatenated DER, may span indices
	nvChainLast     = 0x01C001FF
	maxChainCerts   = 8
	maxNVIndexBytes = 16 * 1024
)

// readNVChain returns the DER intermediates stored in the TPM's EK chain NV indices (Intel ODCA PTT,
// some Infineon/Nuvoton parts). Errors are swallowed: the chain is optional, the server can also fetch
// intermediates via AIA from vendor hosts.
func readNVChain() [][]byte {
	ctx, err := tbs.CreateContext(tbs.TPMVersion20, tbs.IncludeTPM20)
	if err != nil {
		return nil
	}
	rw := tpmutil.FromContext(ctx)
	defer rw.Close()

	vals, _, err := tpm2.GetCapability(rw, tpm2.CapabilityHandles, 256, nvChainFirst)
	if err != nil {
		return nil
	}
	var out [][]byte
	for _, v := range vals {
		h, ok := v.(tpmutil.Handle)
		if !ok || h < nvChainFirst || h > nvChainLast {
			continue
		}
		data, err := tpm2.NVReadEx(rw, h, h, "", 0)
		if err != nil || len(data) == 0 || len(data) > maxNVIndexBytes {
			continue
		}
		for len(data) > 0 && len(out) < maxChainCerts {
			var raw asn1.RawValue
			rest, err := asn1.Unmarshal(data, &raw)
			if err != nil {
				break
			}
			if _, err := x509.ParseCertificate(raw.FullBytes); err == nil {
				out = append(out, raw.FullBytes)
			}
			data = rest
		}
	}
	return out
}

// readNVEKCert reads the RSA EK certificate directly from NV (fallback when the PCP store is unreadable).
func readNVEKCert(ek *rsa.PublicKey) *x509.Certificate {
	ctx, err := tbs.CreateContext(tbs.TPMVersion20, tbs.IncludeTPM20)
	if err != nil {
		return nil
	}
	rw := tpmutil.FromContext(ctx)
	defer rw.Close()
	data, err := tpm2.NVReadEx(rw, nvRSAEKCert, nvRSAEKCert, "", 0)
	if err != nil || len(data) > maxNVIndexBytes {
		return nil
	}
	c, err := attest.ParseEKCertificate(data)
	if err != nil {
		return nil
	}
	if p, ok := c.PublicKey.(*rsa.PublicKey); ok && p.Equal(ek) {
		return c
	}
	return nil
}
