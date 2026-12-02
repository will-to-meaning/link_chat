package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"time"

	"link-chat/pkg/protocol"
)

var attachmentHTTP = &http.Client{
	Timeout: 2 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (t *Transport) GetAttachmentQuota(ctx context.Context) (protocol.AttachmentQuotaStatus, error) {
	frame, err := t.Call(ctx, protocol.OpAttachmentQuota, nil, 5*time.Second)
	if err != nil {
		return protocol.AttachmentQuotaStatus{}, err
	}
	var reply protocol.ResPayload
	if err := protocol.DecodePayload(frame.Payload, &reply); err != nil {
		return protocol.AttachmentQuotaStatus{}, err
	}
	if frame.Type != protocol.TypeRes {
		return protocol.AttachmentQuotaStatus{}, protocol.NewErrorCode(reply.Code)
	}
	var status protocol.AttachmentQuotaStatus
	err = protocol.DecodePayload(reply.Data, &status)
	return status, err
}

func (t *Transport) attachmentRequest(ctx context.Context, method, id, token string, body io.Reader) (*http.Request, error) {
	u, err := url.Parse(t.ServerURL)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	default:
		return nil, errors.New("invalid attachment server scheme")
	}
	u.Path = path.Dir(u.Path)
	u.RawPath, u.RawQuery, u.Fragment = "", "", ""
	req, err := http.NewRequestWithContext(ctx, method, u.JoinPath("attachments", url.PathEscape(id)).String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return req, nil
}

func attachmentResponseError(res *http.Response) error {
	var failure protocol.ResPayload
	if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&failure) == nil && failure.Code != "" {
		return protocol.NewErrorCode(failure.Code)
	}
	return errors.New(res.Status)
}

func (t *Transport) UploadAttachment(ctx context.Context, token string, message protocol.SendMessageReq, file protocol.Attachment, body io.Reader) (protocol.Message, error) {
	req, err := t.attachmentRequest(ctx, http.MethodPost, message.ConversationID, token, body)
	if err != nil {
		return protocol.Message{}, err
	}
	req.ContentLength = file.Size
	if file.Size == 0 {
		req.Body = http.NoBody
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Link-Chat-Filename", base64.RawURLEncoding.EncodeToString([]byte(file.Name)))
	req.Header.Set("Link-Chat-Caption", base64.RawURLEncoding.EncodeToString([]byte(message.Body)))
	req.Header.Set("Link-Chat-Message-ID", message.ClientMsgID)
	res, err := attachmentHTTP.Do(req)
	if err != nil {
		return protocol.Message{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return protocol.Message{}, attachmentResponseError(res)
	}
	var result protocol.MessageEvent
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result); err != nil {
		return protocol.Message{}, err
	}
	if result.Message.ID == "" || result.Message.ConversationID != message.ConversationID ||
		result.Message.ClientMsgID != message.ClientMsgID || (result.Message.Attachment == nil && !result.Message.Deleted) {
		return protocol.Message{}, errors.New("invalid attachment message")
	}
	return result.Message, nil
}

func (t *Transport) DownloadAttachment(ctx context.Context, token, id string, size int64, dst io.Writer) error {
	if size < 0 || size > protocol.MaxAttachmentBytes {
		return errors.New("invalid attachment size")
	}
	req, err := t.attachmentRequest(ctx, http.MethodGet, id, token, nil)
	if err != nil {
		return err
	}
	res, err := attachmentHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return attachmentResponseError(res)
	}
	n, err := io.Copy(dst, io.LimitReader(res.Body, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("attachment size mismatch")
	}
	return nil
}
