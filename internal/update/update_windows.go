//go:build windows

package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Signer is the name in the code signing certificate of web4win.
const Signer = "Maussoft B.V."

var procCryptMsgGetParam = windows.NewLazySystemDLL("crypt32.dll").NewProc("CryptMsgGetParam")

const cmsgSignerCertInfoParam = 7 // CMSG_SIGNER_CERT_INFO_PARAM

// verifySignature checks that the file (an exe or an MSI) has a valid
// Authenticode signature that Windows trusts, and that it is signed by
// Signer.
func verifySignature(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	fi := windows.WinTrustFileInfo{FilePath: p}
	fi.Size = uint32(unsafe.Sizeof(fi))
	td := windows.WinTrustData{
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_NONE,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&fi),
	}
	td.Size = uint32(unsafe.Sizeof(td))
	verr := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &td)
	td.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &td)
	if verr != nil {
		return fmt.Errorf("the signature is not valid: %w", verr)
	}
	name, err := signerName(p)
	if err != nil {
		return err
	}
	if name != Signer {
		return fmt.Errorf("signed by %q, not by %s", name, Signer)
	}
	return nil
}

// signerName returns the name of the certificate that signed the file: the
// one the signer info points at, not just any certificate in the file.
func signerName(p *uint16) (string, error) {
	var enc, contentType, formatType uint32
	var store, msg windows.Handle
	err := windows.CryptQueryObject(windows.CERT_QUERY_OBJECT_FILE, unsafe.Pointer(p),
		windows.CERT_QUERY_CONTENT_FLAG_PKCS7_SIGNED_EMBED, windows.CERT_QUERY_FORMAT_FLAG_BINARY, 0,
		&enc, &contentType, &formatType, &store, &msg, nil)
	if err != nil {
		return "", fmt.Errorf("reading the signature: %w", err)
	}
	defer windows.CertCloseStore(store, 0)
	defer cryptMsgClose(msg)

	var n uint32
	if r, _, err := procCryptMsgGetParam.Call(uintptr(msg), cmsgSignerCertInfoParam, 0, 0, uintptr(unsafe.Pointer(&n))); r == 0 {
		return "", fmt.Errorf("reading the signer: %w", err)
	}
	buf := make([]byte, n)
	if r, _, err := procCryptMsgGetParam.Call(uintptr(msg), cmsgSignerCertInfoParam, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return "", fmt.Errorf("reading the signer: %w", err)
	}
	cert, err := windows.CertFindCertificateInStore(store, windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, 0,
		windows.CERT_FIND_SUBJECT_CERT, unsafe.Pointer(&buf[0]), nil)
	if err != nil {
		return "", fmt.Errorf("finding the signer certificate: %w", err)
	}
	defer windows.CertFreeCertificateContext(cert)
	name := make([]uint16, 256)
	l := windows.CertGetNameString(cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &name[0], uint32(len(name)))
	if l <= 1 {
		return "", errors.New("the signer certificate has no name")
	}
	return windows.UTF16ToString(name[:l]), nil
}

var procCryptMsgClose = windows.NewLazySystemDLL("crypt32.dll").NewProc("CryptMsgClose")

func cryptMsgClose(msg windows.Handle) { procCryptMsgClose.Call(uintptr(msg)) }

// InstallOnExit installs a downloaded MSI silently, for the current user,
// when this is the last running web4win: with other windows open the exe
// is in use. It starts msiexec and returns; the caller then exits.
func (u *Updater) InstallOnExit(p *Pending) {
	if !u.Installed || p == nil || others(u.Exe) {
		return
	}
	if _, err := os.Stat(p.Path); err != nil {
		return
	}
	cmd := exec.Command("msiexec.exe", "/i", p.Path, "/qn", "/norestart",
		"/l", filepath.Join(u.Dir, "install.log"))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Start()
}

// others tells whether another process runs the same exe.
func others(exe string) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	self := uint32(os.Getpid())
	base := strings.ToLower(filepath.Base(exe))
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == self || strings.ToLower(windows.UTF16ToString(pe.ExeFile[:])) != base {
			continue
		}
		if path := processPath(pe.ProcessID); path == "" || strings.EqualFold(path, exe) {
			return true
		}
	}
	return false
}

// processPath returns the exe of a process, or "" when it cannot be read.
func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
