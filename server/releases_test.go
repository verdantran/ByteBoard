package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// testReleaseKey swaps the release key for one the test holds, and returns
// a function that signs with it as the release workflow does.
func testReleaseKey(t *testing.T) func(img string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	old := releaseKeyPEM
	releaseKeyPEM = pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	t.Cleanup(func() { releaseKeyPEM = old })
	return func(img string) []byte {
		sum := sha256.Sum256([]byte(img))
		sig, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		return sig
	}
}

type fakeRelease struct {
	tag        string
	draft, pre bool
	files      map[string]string // asset name -> content
}

// releaseGitHub serves releases of me/board the way GitHub's API does.
func releaseGitHub(t *testing.T, releases *[]fakeRelease) *GitHub {
	t.Helper()
	mux := http.NewServeMux()
	assets := map[string]string{}
	mux.HandleFunc("/api/repos/me/board/releases", func(w http.ResponseWriter, r *http.Request) {
		type asset struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		}
		type release struct {
			Tag        string  `json:"tag_name"`
			Draft      bool    `json:"draft"`
			Prerelease bool    `json:"prerelease"`
			Assets     []asset `json:"assets"`
		}
		var out []release
		id := 0
		for _, rel := range *releases {
			o := release{Tag: rel.tag, Draft: rel.draft, Prerelease: rel.pre}
			for name, content := range rel.files {
				id++
				o.Assets = append(o.Assets, asset{id, name})
				assets[fmt.Sprint(id)] = content
			}
			out = append(out, o)
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/api/repos/me/board/releases/assets/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/octet-stream" {
			http.Error(w, "asked for the asset's details, not the file", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, assets[r.PathValue("id")])
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &GitHub{API: srv.URL + "/api", Raw: srv.URL + "/raw", Client: srv.Client()}
}

func releaseServer(t *testing.T, releases *[]fakeRelease) (*Server, http.Handler) {
	t.Helper()
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(t.TempDir(), fakeRenderer{}, WithStore(st), WithGitHub(releaseGitHub(t, releases)), WithFirmwareRepo("me/board"))
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Routes(NewAuth(testPassword))
}

func signedRelease(sign func(string) []byte, version string) fakeRelease {
	img := fakeFirmware(version)
	return fakeRelease{tag: releaseTagPrefix + version, files: map[string]string{releaseImageName: img, releaseSigName: string(sign(img))}}
}

func TestReleaseIsFetchedAndSigned(t *testing.T) {
	sign := testReleaseKey(t)
	draft, pre := signedRelease(sign, "9.0.0"), signedRelease(sign, "8.0.0")
	draft.draft, pre.pre = true, true
	releases := []fakeRelease{
		draft, pre,
		{tag: "server-v7.0.0", files: map[string]string{releaseImageName: "x", releaseSigName: "y"}},
		{tag: releaseTagPrefix + "6.0.0", files: map[string]string{releaseImageName: fakeFirmware("6.0.0")}}, // no signature attached
		signedRelease(sign, "0.2.0"),
		signedRelease(sign, "0.3.0"),
	}
	s, h := releaseServer(t, &releases)
	id, token := pair(t, h, "Kitchen")

	if rec := do(h, "POST", "/api/firmware/check", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous check: %d", rec.Code)
	}
	rec := do(h, "POST", "/api/firmware/check", "", bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	got := decode[struct {
		Firmware *Firmware
		Releases releaseView
	}](t, rec)
	if got.Firmware == nil || got.Firmware.Version != "0.3.0" || got.Firmware.Source != "release" || got.Firmware.Signature == "" {
		t.Fatalf("stored = %+v", got.Firmware)
	}
	if !got.Releases.Auto || got.Releases.Latest != "0.3.0" || got.Releases.CheckedAt == nil || got.Releases.Error != "" {
		t.Fatalf("releases = %+v", got.Releases)
	}

	// The device is given the signature with the update.
	u := decode[updateEvent](t, deviceDo(h, "/api/device/events", token, map[string]string{"X-Firmware-Version": "0.2.0"})).Update
	sig, err := base64.StdEncoding.DecodeString(u.Sig)
	if err != nil || !releaseSigned(s.firmwareImage, sig) || !u.Prompt {
		t.Fatalf("update = %+v", u)
	}
	_ = id

	// Nothing newer: a second check changes nothing.
	added := s.firmware.AddedAt
	if v, err := s.CheckFirmwareRelease(context.Background()); err != nil || v != "" || !s.firmware.AddedAt.Equal(added) {
		t.Fatalf("second check stored %q, err %v", v, err)
	}
	// A newer release replaces it.
	releases = append(releases, signedRelease(sign, "0.10.0"))
	if v, err := s.CheckFirmwareRelease(context.Background()); err != nil || v != "0.10.0" {
		t.Fatalf("newer release: stored %q, err %v", v, err)
	}
}

func TestReleaseWithBadSignatureIsRefused(t *testing.T) {
	sign := testReleaseKey(t)
	good := fakeFirmware("0.3.0")
	for name, rel := range map[string]fakeRelease{
		"signature of another image":  {tag: releaseTagPrefix + "0.3.0", files: map[string]string{releaseImageName: good, releaseSigName: string(sign(fakeFirmware("0.3.1")))}},
		"image changed after signing": {tag: releaseTagPrefix + "0.3.0", files: map[string]string{releaseImageName: good[:len(good)-1] + "x", releaseSigName: string(sign(good))}},
		"version isn't the tag's":     signedRelease(sign, "0.4.0"),
	} {
		if name == "version isn't the tag's" {
			rel.tag = releaseTagPrefix + "0.5.0"
		}
		releases := []fakeRelease{rel}
		s, h := releaseServer(t, &releases)
		rec := do(h, "POST", "/api/firmware/check", "", bearer)
		if rec.Code != http.StatusBadGateway || s.firmware != nil {
			t.Errorf("%s: %d %s, stored %+v", name, rec.Code, rec.Body, s.firmware)
		}
		if view := decode[struct{ Releases releaseView }](t, do(h, "GET", "/api/firmware", "", bearer)); view.Releases.Error == "" {
			t.Errorf("%s: the dashboard isn't told why", name)
		}
	}
}

func TestUploadedFirmwareKeepsItsPlace(t *testing.T) {
	sign := testReleaseKey(t)
	releases := []fakeRelease{signedRelease(sign, "0.3.0")}
	s, h := releaseServer(t, &releases)

	// A development build was uploaded: no release replaces it unasked.
	if rec := do(h, "PUT", "/api/firmware", fakeFirmware("70bd3f4-dirty"), bearer); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	if v, err := s.CheckFirmwareRelease(context.Background()); err != nil || v != "" || s.firmware.Version != "70bd3f4-dirty" {
		t.Fatalf("check over an upload: stored %q, err %v, have %s", v, err, s.firmware.Version)
	}

	// An upload may carry the release's signature, and it must be right.
	img := fakeFirmware("0.2.0")
	q := "?sig=" + url.QueryEscape(base64.StdEncoding.EncodeToString(sign(img)))
	if rec := do(h, "PUT", "/api/firmware"+q, fakeFirmware("0.2.1"), bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("upload with another image's signature: %d", rec.Code)
	}
	rec := do(h, "PUT", "/api/firmware"+q, img, bearer)
	if rec.Code != http.StatusOK || decode[struct{ Firmware Firmware }](t, rec).Firmware.Signature == "" {
		t.Fatalf("signed upload: %d %s", rec.Code, rec.Body)
	}

	// Turned off, and back on.
	rec = do(h, "PUT", "/api/firmware/releases", `{"auto":false}`, bearer)
	if rec.Code != http.StatusOK || decode[struct{ Releases releaseView }](t, rec).Releases.Auto {
		t.Fatalf("turning checks off: %d %s", rec.Code, rec.Body)
	}
	if !s.releases.Off {
		t.Fatal("still on")
	}
}

// The server and the firmware must hold the same release key.
func TestReleaseKeyMatchesFirmware(t *testing.T) {
	theirs, err := os.ReadFile("../firmware/release_key.pub")
	if err != nil {
		t.Skip("the firmware folder isn't here")
	}
	if !bytes.Equal(bytes.TrimSpace(theirs), bytes.TrimSpace(releaseKeyPEM)) {
		t.Fatal("builtin/firmware_release_key.pub and ../firmware/release_key.pub differ")
	}
	if block, _ := pem.Decode(releaseKeyPEM); block == nil || !strings.Contains(string(releaseKeyPEM), "PUBLIC KEY") {
		t.Fatal("the release key isn't a PEM public key")
	}
}
