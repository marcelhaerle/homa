package automation

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

const (
	sftpPacketInit     = 1
	sftpPacketVersion  = 2
	sftpPacketOpen     = 3
	sftpPacketClose    = 4
	sftpPacketRead     = 5
	sftpPacketWrite    = 6
	sftpPacketRemove   = 13
	sftpPacketRename   = 18
	sftpPacketStatus   = 101
	sftpPacketHandle   = 102
	sftpPacketData     = 103
	sftpPacketExtended = 200

	sftpStatusOK         = 0
	sftpStatusEOF        = 1
	sftpStatusNoSuchFile = 2

	sftpFlagRead  = 0x00000001
	sftpFlagWrite = 0x00000002
	sftpFlagCreat = 0x00000008
	sftpFlagTrunc = 0x00000010

	sftpChunkSize      = 32768
	sftpMaxPacketBytes = 4 << 20
)

type sshTargetParams struct {
	host            string
	port            int
	user            string
	remoteFilePath  string
	caddyConfigPath string
	hostKeyRaw      string
	privateKey      string
	passphrase      string
	timeout         time.Duration
}

func parseSSHTargetParams(target TargetRuntime) (sshTargetParams, error) {
	host, err := requiredStringConfig(target.Config, "ssh_host")
	if err != nil {
		return sshTargetParams{}, err
	}
	user, err := requiredStringConfig(target.Config, "ssh_user")
	if err != nil {
		return sshTargetParams{}, err
	}
	remoteFilePath, err := requiredStringConfig(target.Config, "remote_file_path")
	if err != nil {
		return sshTargetParams{}, err
	}
	port, err := optionalIntConfig(target.Config, "ssh_port", defaultSSHPort)
	if err != nil {
		return sshTargetParams{}, err
	}
	timeoutSec, _ := optionalTimeoutConfig(target.Config, "timeout_seconds")
	caddyCfgPath, _ := optionalStringConfig(target.Config, "caddy_config_path")
	hostKeyRaw, _ := optionalStringConfig(target.Config, "ssh_host_key")

	privateKey := strings.TrimSpace(target.Secrets["ssh_private_key"])
	if privateKey == "" {
		return sshTargetParams{}, errors.New("SSH private key is missing for this Caddy target")
	}

	return sshTargetParams{
		host:            host,
		port:            port,
		user:            user,
		remoteFilePath:  remoteFilePath,
		caddyConfigPath: caddyCfgPath,
		hostKeyRaw:      hostKeyRaw,
		privateKey:      privateKey,
		passphrase:      target.Secrets["ssh_passphrase"],
		timeout:         time.Duration(timeoutSec) * time.Second,
	}, nil
}

func dialCaddySSH(ctx context.Context, params sshTargetParams) (*ssh.Client, error) {
	var (
		signer ssh.Signer
		err    error
	)
	if params.passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(params.privateKey), []byte(params.passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey([]byte(params.privateKey))
	}
	if err != nil {
		return nil, errors.New("failed to parse SSH private key (check key format or passphrase)")
	}

	hostKeyCallback := ssh.InsecureIgnoreHostKey() // #nosec G106 -- opt-in fallback when ssh_host_key is not pinned
	if params.hostKeyRaw != "" {
		pinnedKey, _, _, _, parseErr := ssh.ParseAuthorizedKey([]byte(params.hostKeyRaw))
		if parseErr != nil {
			return nil, errors.New("configured ssh_host_key is not a valid OpenSSH public key")
		}
		hostKeyCallback = ssh.FixedHostKey(pinnedKey)
	}

	addr := net.JoinHostPort(params.host, strconv.Itoa(params.port))
	dialer := &net.Dialer{Timeout: params.timeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("reach SSH host %s: %w", addr, err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = rawConn.SetDeadline(deadline)
	} else {
		_ = rawConn.SetDeadline(time.Now().Add(params.timeout))
	}

	sshCfg := &ssh.ClientConfig{
		User:            params.user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: hostKeyCallback,
		Timeout:         params.timeout,
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("SSH authentication or host key verification failed for %s@%s: %w", params.user, addr, err)
	}
	// Clear handshake deadline once session is established; per-operation contexts manage timeouts.
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(sshConn, chans, reqs), nil
}

func (p *CaddyProvider) inspectSSH(ctx context.Context, target TargetRuntime) (RemoteState, error) {
	params, err := parseSSHTargetParams(target)
	if err != nil {
		return RemoteState{}, err
	}

	sshClient, err := dialCaddySSH(ctx, params)
	if err != nil {
		return RemoteState{}, err
	}
	defer func() {
		_ = sshClient.Close()
	}()

	sftp, err := openSFTPClient(sshClient)
	if err != nil {
		return RemoteState{}, fmt.Errorf("open SFTP session on %s: %w", params.host, err)
	}
	defer func() {
		_ = sftp.Close()
	}()

	data, exists, err := sftp.ReadFile(params.remoteFilePath)
	if err != nil {
		return RemoteState{}, fmt.Errorf("read remote Caddyfile %q over SFTP: %w", params.remoteFilePath, err)
	}
	return buildCaddyFileRemoteState(CaddyDeliverySSHSFTP, "remote_file_path", params.remoteFilePath, data, exists, map[string]any{
		"ssh_host": params.host,
	}), nil
}

func (p *CaddyProvider) applySSH(ctx context.Context, target TargetRuntime, plan PlanResult, emit func(ProgressEvent)) (ApplyResult, error) {
	params, err := parseSSHTargetParams(target)
	if err != nil {
		return ApplyResult{}, err
	}

	actionable := actionablePlanChanges(plan.Changes)
	result := ApplyResult{Changes: make([]ResourceChange, 0, len(actionable))}
	const totalSteps = 3

	emitProgress(emit, "info", params.remoteFilePath, fmt.Sprintf("Connecting via SSH to %s@%s:%d...", params.user, params.host, params.port), 0, totalSteps)

	sshClient, err := dialCaddySSH(ctx, params)
	if err != nil {
		result.Failed = 1
		emitProgress(emit, "error", params.remoteFilePath, fmt.Sprintf("SSH connection failed: %v", err), 0, totalSteps)
		return result, err
	}
	defer func() {
		_ = sshClient.Close()
	}()

	sftp, err := openSFTPClient(sshClient)
	if err != nil {
		result.Failed = 1
		emitProgress(emit, "error", params.remoteFilePath, fmt.Sprintf("Failed to open SFTP subsystem: %v", err), 0, totalSteps)
		return result, fmt.Errorf("open SFTP subsystem: %w", err)
	}
	defer func() {
		_ = sftp.Close()
	}()

	// Snapshot previous remote file so we can roll back atomically if `caddy validate` or `caddy reload` fails.
	prevContent, prevExisted, err := sftp.ReadFile(params.remoteFilePath)
	if err != nil {
		result.Failed = 1
		return result, fmt.Errorf("snapshot existing remote file %q: %w", params.remoteFilePath, err)
	}

	finalContent := spliceCaddyManagedSection(string(prevContent), plan.RenderedDocument)

	emitProgress(emit, "info", params.remoteFilePath, fmt.Sprintf("Uploading rendered Caddyfile (%d bytes) atomically via SFTP to %s...", len(finalContent), params.remoteFilePath), 0, totalSteps)
	if err := sftp.WriteFileAtomically(params.remoteFilePath, []byte(finalContent)); err != nil {
		result.Failed = 1
		emitProgress(emit, "error", params.remoteFilePath, fmt.Sprintf("SFTP atomic upload failed: %v", err), 0, totalSteps)
		return result, fmt.Errorf("atomic SFTP upload to %q: %w", params.remoteFilePath, err)
	}
	emitProgress(emit, "info", params.remoteFilePath, fmt.Sprintf("Atomically uploaded %s via SFTP.", params.remoteFilePath), 1, totalSteps)

	rollback := func() error {
		if prevExisted {
			return sftp.WriteFileAtomically(params.remoteFilePath, prevContent)
		}
		return sftp.Remove(params.remoteFilePath)
	}

	validateCmd, reloadCmd := buildRemoteCaddyCommands(params.remoteFilePath, params.caddyConfigPath)

	// Step 2: Execute `caddy validate` BEFORE `caddy reload`. Abort and roll back on failure!
	emitProgress(emit, "info", params.remoteFilePath, fmt.Sprintf("Validating Caddy configuration remotely (%s)...", validateCmd), 1, totalSteps)
	validateCtx, cancelValidate := context.WithTimeout(ctx, params.timeout)
	validateOut, validateErr := runSSHCommand(validateCtx, sshClient, validateCmd)
	cancelValidate()
	if validateErr != nil {
		result.Failed = 1
		rbErr := rollback()
		msg := fmt.Sprintf("Remote caddy validate failed (aborted before reload): %v", validateErr)
		if trimmed := strings.TrimSpace(validateOut); trimmed != "" {
			msg = fmt.Sprintf("%s — %s", msg, trimmed)
		}
		if rbErr != nil {
			msg = fmt.Sprintf("%s; rollback also failed: %v", msg, rbErr)
		} else {
			msg = fmt.Sprintf("%s; rolled back %s cleanly", msg, params.remoteFilePath)
		}
		emitProgress(emit, "error", params.remoteFilePath, msg, 1, totalSteps)
		return result, fmt.Errorf("%s", msg)
	}
	emitProgress(emit, "info", params.remoteFilePath, "Remote caddy validate succeeded.", 2, totalSteps)

	// Step 3: Execute `caddy reload`. Roll back on failure.
	emitProgress(emit, "info", params.remoteFilePath, fmt.Sprintf("Reloading Caddy remotely (%s)...", reloadCmd), 2, totalSteps)
	reloadCtx, cancelReload := context.WithTimeout(ctx, params.timeout)
	reloadOut, reloadErr := runSSHCommand(reloadCtx, sshClient, reloadCmd)
	cancelReload()
	if reloadErr != nil {
		result.Failed = 1
		rbErr := rollback()
		msg := fmt.Sprintf("Remote caddy reload failed: %v", reloadErr)
		if trimmed := strings.TrimSpace(reloadOut); trimmed != "" {
			msg = fmt.Sprintf("%s — %s", msg, trimmed)
		}
		if rbErr != nil {
			msg = fmt.Sprintf("%s; rollback also failed: %v", msg, rbErr)
		} else {
			msg = fmt.Sprintf("%s; rolled back %s cleanly", msg, params.remoteFilePath)
		}
		emitProgress(emit, "error", params.remoteFilePath, msg, 2, totalSteps)
		return result, fmt.Errorf("%s", msg)
	}

	result.Applied = max(1, len(actionable))
	result.Changes = actionable
	emitProgress(emit, "info", params.remoteFilePath, fmt.Sprintf("Remote caddy reload succeeded (%d changes applied).", result.Applied), 3, totalSteps)
	return result, nil
}

func buildRemoteCaddyCommands(remoteFilePath, caddyConfigPath string) (validateCmd, reloadCmd string) {
	cfgPath := strings.TrimSpace(caddyConfigPath)
	if cfgPath == "" {
		cfgPath = strings.TrimSpace(remoteFilePath)
	}
	quoted := shellSingleQuote(cfgPath)
	return "caddy validate --config " + quoted + " --adapter caddyfile",
		"caddy reload --config " + quoted + " --adapter caddyfile"
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func runSSHCommand(ctx context.Context, client *ssh.Client, command string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("create SSH session: %w", err)
	}
	defer func() {
		_ = session.Close()
	}()

	var combined bytes.Buffer
	session.Stdout = &combined
	session.Stderr = &combined

	done := make(chan error, 1)
	go func() {
		done <- session.Run(command)
	}()

	select {
	case err := <-done:
		return combined.String(), err
	case <-ctx.Done():
		_ = session.Close()
		return combined.String(), ctx.Err()
	}
}

// sftpClient is a minimal RFC SFTP v3 client built directly on golang.org/x/crypto/ssh.
type sftpClient struct {
	ch          ssh.Channel
	nextID      uint32
	posixRename bool
}

func openSFTPClient(client *ssh.Client) (*sftpClient, error) {
	ch, reqs, err := client.OpenChannel("session", nil)
	if err != nil {
		return nil, fmt.Errorf("open session channel: %w", err)
	}
	go ssh.DiscardRequests(reqs)

	ok, err := ch.SendRequest("subsystem", true, ssh.Marshal(struct{ Name string }{Name: "sftp"}))
	if err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("request sftp subsystem: %w", err)
	}
	if !ok {
		_ = ch.Close()
		return nil, errors.New("remote SSH server rejected sftp subsystem")
	}

	sc := &sftpClient{ch: ch, nextID: 1}
	if err := sc.init(); err != nil {
		_ = ch.Close()
		return nil, err
	}
	return sc, nil
}

func (s *sftpClient) Close() error {
	return s.ch.Close()
}

func (s *sftpClient) init() error {
	payload := make([]byte, 4)
	binary.BigEndian.PutUint32(payload, 3)
	if err := s.writePacket(sftpPacketInit, payload); err != nil {
		return fmt.Errorf("send SFTP INIT: %w", err)
	}
	pktType, body, err := s.readPacket()
	if err != nil {
		return fmt.Errorf("read SFTP VERSION: %w", err)
	}
	if pktType != sftpPacketVersion || len(body) < 4 {
		return fmt.Errorf("unexpected SFTP handshake response type %d", pktType)
	}
	rest := body[4:]
	for len(rest) > 0 {
		extName, rem1, ok1 := sftpReadString(rest)
		if !ok1 {
			break
		}
		_, rem2, ok2 := sftpReadString(rem1)
		if !ok2 {
			break
		}
		if extName == "posix-rename@openssh.com" {
			s.posixRename = true
		}
		rest = rem2
	}
	return nil
}

func (s *sftpClient) ReadFile(remotePath string) ([]byte, bool, error) {
	handle, exists, err := s.open(remotePath, sftpFlagRead)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, nil
	}
	defer func() {
		_ = s.closeHandle(handle)
	}()

	var out bytes.Buffer
	var offset uint64
	for {
		chunk, eof, readErr := s.readChunk(handle, offset, sftpChunkSize)
		if readErr != nil {
			return nil, true, readErr
		}
		if len(chunk) > 0 {
			out.Write(chunk)
			offset += uint64(len(chunk))
		}
		if eof {
			break
		}
	}
	return out.Bytes(), true, nil
}

func (s *sftpClient) WriteFileAtomically(remotePath string, data []byte) error {
	dir := path.Dir(remotePath)
	tmpPath := path.Join(dir, fmt.Sprintf(".homa-caddy-%s.tmp", uuid.NewString()[:8]))

	handle, _, err := s.open(tmpPath, sftpFlagWrite|sftpFlagCreat|sftpFlagTrunc)
	if err != nil {
		return fmt.Errorf("open temp remote file %q: %w", tmpPath, err)
	}

	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = s.Remove(tmpPath)
		}
	}()

	var offset uint64
	for offset < uint64(len(data)) {
		end := min(offset+sftpChunkSize, uint64(len(data)))
		if err := s.writeChunk(handle, offset, data[offset:end]); err != nil {
			_ = s.closeHandle(handle)
			return fmt.Errorf("write temp remote file %q: %w", tmpPath, err)
		}
		offset = end
	}
	if err := s.closeHandle(handle); err != nil {
		return fmt.Errorf("close temp remote file %q: %w", tmpPath, err)
	}

	if err := s.rename(tmpPath, remotePath); err != nil {
		return fmt.Errorf("atomic rename %q → %q: %w", tmpPath, remotePath, err)
	}
	cleanupTmp = false
	return nil
}

func (s *sftpClient) Remove(remotePath string) error {
	reqID := s.allocID()
	var buf []byte
	buf = sftpAppendUint32(buf, reqID)
	buf = sftpAppendString(buf, remotePath)
	if err := s.writePacket(sftpPacketRemove, buf); err != nil {
		return err
	}
	code, msg, err := s.expectStatus(reqID)
	if err != nil {
		return err
	}
	if code != sftpStatusOK && code != sftpStatusNoSuchFile {
		return fmt.Errorf("SFTP remove %q failed (code %d): %s", remotePath, code, msg)
	}
	return nil
}

func (s *sftpClient) open(remotePath string, pflags uint32) (string, bool, error) {
	reqID := s.allocID()
	var buf []byte
	buf = sftpAppendUint32(buf, reqID)
	buf = sftpAppendString(buf, remotePath)
	buf = sftpAppendUint32(buf, pflags)
	buf = sftpAppendUint32(buf, 0) // empty ATTRS flags
	if err := s.writePacket(sftpPacketOpen, buf); err != nil {
		return "", false, err
	}

	pktType, body, err := s.readPacket()
	if err != nil {
		return "", false, err
	}
	switch pktType {
	case sftpPacketHandle:
		if len(body) < 4 {
			return "", false, errors.New("malformed SFTP HANDLE packet")
		}
		handle, _, ok := sftpReadString(body[4:])
		if !ok {
			return "", false, errors.New("malformed SFTP handle string")
		}
		return handle, true, nil
	case sftpPacketStatus:
		code, msg := parseSFTPStatus(body)
		if code == sftpStatusNoSuchFile {
			return "", false, nil
		}
		return "", false, fmt.Errorf("SFTP open %q failed (code %d): %s", remotePath, code, msg)
	default:
		return "", false, fmt.Errorf("unexpected SFTP response %d for OPEN", pktType)
	}
}

func (s *sftpClient) readChunk(handle string, offset uint64, length uint32) ([]byte, bool, error) {
	reqID := s.allocID()
	var buf []byte
	buf = sftpAppendUint32(buf, reqID)
	buf = sftpAppendString(buf, handle)
	buf = sftpAppendUint64(buf, offset)
	buf = sftpAppendUint32(buf, length)
	if err := s.writePacket(sftpPacketRead, buf); err != nil {
		return nil, false, err
	}

	pktType, body, err := s.readPacket()
	if err != nil {
		return nil, false, err
	}
	switch pktType {
	case sftpPacketData:
		if len(body) < 4 {
			return nil, false, errors.New("malformed SFTP DATA packet")
		}
		data, _, ok := sftpReadBytes(body[4:])
		if !ok {
			return nil, false, errors.New("malformed SFTP DATA payload")
		}
		return data, len(data) == 0, nil
	case sftpPacketStatus:
		code, msg := parseSFTPStatus(body)
		if code == sftpStatusEOF {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("SFTP read failed (code %d): %s", code, msg)
	default:
		return nil, false, fmt.Errorf("unexpected SFTP response %d for READ", pktType)
	}
}

func (s *sftpClient) writeChunk(handle string, offset uint64, chunk []byte) error {
	reqID := s.allocID()
	var buf []byte
	buf = sftpAppendUint32(buf, reqID)
	buf = sftpAppendString(buf, handle)
	buf = sftpAppendUint64(buf, offset)
	buf = sftpAppendBytes(buf, chunk)
	if err := s.writePacket(sftpPacketWrite, buf); err != nil {
		return err
	}
	code, msg, err := s.expectStatus(reqID)
	if err != nil {
		return err
	}
	if code != sftpStatusOK {
		return fmt.Errorf("SFTP write failed (code %d): %s", code, msg)
	}
	return nil
}

func (s *sftpClient) closeHandle(handle string) error {
	reqID := s.allocID()
	var buf []byte
	buf = sftpAppendUint32(buf, reqID)
	buf = sftpAppendString(buf, handle)
	if err := s.writePacket(sftpPacketClose, buf); err != nil {
		return err
	}
	code, msg, err := s.expectStatus(reqID)
	if err != nil {
		return err
	}
	if code != sftpStatusOK {
		return fmt.Errorf("SFTP close failed (code %d): %s", code, msg)
	}
	return nil
}

func (s *sftpClient) rename(oldPath, newPath string) error {
	reqID := s.allocID()
	var buf []byte
	buf = sftpAppendUint32(buf, reqID)
	pktType := byte(sftpPacketRename)
	if s.posixRename {
		pktType = sftpPacketExtended
		buf = sftpAppendString(buf, "posix-rename@openssh.com")
	}
	buf = sftpAppendString(buf, oldPath)
	buf = sftpAppendString(buf, newPath)
	if err := s.writePacket(pktType, buf); err != nil {
		return err
	}
	code, msg, err := s.expectStatus(reqID)
	if err != nil {
		return err
	}
	if code != sftpStatusOK {
		return fmt.Errorf("SFTP rename failed (code %d): %s", code, msg)
	}
	return nil
}

func (s *sftpClient) expectStatus(expectedReqID uint32) (uint32, string, error) {
	pktType, body, err := s.readPacket()
	if err != nil {
		return 0, "", err
	}
	if pktType != sftpPacketStatus {
		return 0, "", fmt.Errorf("expected SFTP STATUS packet, got type %d", pktType)
	}
	if len(body) >= 4 {
		respID := binary.BigEndian.Uint32(body[0:4])
		if respID != expectedReqID {
			return 0, "", fmt.Errorf("mismatched SFTP STATUS request ID: got %d, want %d", respID, expectedReqID)
		}
	}
	code, msg := parseSFTPStatus(body)
	return code, msg, nil
}

func (s *sftpClient) allocID() uint32 {
	id := s.nextID
	s.nextID++
	return id
}

func (s *sftpClient) writePacket(pktType byte, payload []byte) error {
	header := make([]byte, 5)
	binary.BigEndian.PutUint32(header[0:4], uint32(1+len(payload)))
	header[4] = pktType
	if _, err := s.ch.Write(header); err != nil {
		return err
	}
	_, err := s.ch.Write(payload)
	return err
}

func (s *sftpClient) readPacket() (byte, []byte, error) {
	lenBuf := make([]byte, 4)
	if _, err := io.ReadFull(s.ch, lenBuf); err != nil {
		return 0, nil, err
	}
	pktLen := binary.BigEndian.Uint32(lenBuf)
	if pktLen == 0 || pktLen > sftpMaxPacketBytes {
		return 0, nil, fmt.Errorf("invalid SFTP packet length %d", pktLen)
	}
	body := make([]byte, pktLen)
	if _, err := io.ReadFull(s.ch, body); err != nil {
		return 0, nil, err
	}
	return body[0], body[1:], nil
}

func parseSFTPStatus(body []byte) (uint32, string) {
	if len(body) < 8 {
		return 0, "malformed status packet"
	}
	code := binary.BigEndian.Uint32(body[4:8])
	msg, _, _ := sftpReadString(body[8:])
	return code, msg
}

func sftpAppendUint32(buf []byte, v uint32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return append(buf, b[:]...)
}

func sftpAppendUint64(buf []byte, v uint64) []byte {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	return append(buf, b[:]...)
}

func sftpAppendString(buf []byte, s string) []byte {
	buf = sftpAppendUint32(buf, uint32(len(s)))
	return append(buf, s...)
}

func sftpAppendBytes(buf []byte, data []byte) []byte {
	buf = sftpAppendUint32(buf, uint32(len(data)))
	return append(buf, data...)
}

func sftpReadString(b []byte) (string, []byte, bool) {
	raw, rem, ok := sftpReadBytes(b)
	if !ok {
		return "", nil, false
	}
	return string(raw), rem, true
}

func sftpReadBytes(b []byte) ([]byte, []byte, bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b[:4])
	if uint32(len(b)-4) < n {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}
