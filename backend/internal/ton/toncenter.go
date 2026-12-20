package ton

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxTonCenterBodyBytes int64 = 4 << 20

type IncomingTransaction struct {
	Hash      string
	Source    string
	ValueNano string
	Memo      string
}

type TransactionFetcher interface {
	FetchTransactions(ctx context.Context, walletAddress string, limit int) ([]IncomingTransaction, error)
}

type TonCenterClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

type tonCenterResponse struct {
	OK     bool                 `json:"ok"`
	Result []tonCenterTxPayload `json:"result"`
	Error  string               `json:"error"`
}

type tonCenterTxPayload struct {
	TransactionID struct {
		Hash string `json:"hash"`
	} `json:"transaction_id"`
	InMsg struct {
		Source  string `json:"source"`
		Value   string `json:"value"`
		Message string `json:"message"`
		MsgData struct {
			Type string `json:"@type"`
			Text string `json:"text"`
		} `json:"msg_data"`
	} `json:"in_msg"`
}

func NewTonCenterClient(baseURL string, apiKey string) *TonCenterClient {
	return &TonCenterClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (c *TonCenterClient) FetchTransactions(ctx context.Context, walletAddress string, limit int) ([]IncomingTransaction, error) {
	if c.baseURL == "" {
		return nil, fmt.Errorf("ton api url is empty")
	}

	endpoint, err := url.Parse(c.baseURL + "/getTransactions")
	if err != nil {
		return nil, fmt.Errorf("parse ton api url: %w", err)
	}

	query := endpoint.Query()
	query.Set("address", walletAddress)
	query.Set("limit", strconv.Itoa(limit))
	query.Set("archival", "false")
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build ton api request: %w", err)
	}
	if c.apiKey != "" {
		req.Header.Set("X-API-Key", c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request ton center: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTonCenterBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read ton center response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ton center returned status %d", resp.StatusCode)
	}

	var parsed tonCenterResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode ton center response: %w", err)
	}
	if !parsed.OK {
		return nil, fmt.Errorf("ton center error: %s", parsed.Error)
	}

	result := make([]IncomingTransaction, 0, len(parsed.Result))
	for _, item := range parsed.Result {
		txHash := strings.TrimSpace(item.TransactionID.Hash)
		source := strings.TrimSpace(item.InMsg.Source)
		valueNano := strings.TrimSpace(item.InMsg.Value)
		if txHash == "" || source == "" || valueNano == "" {
			continue
		}

		memo := extractMemo(item.InMsg.Message, item.InMsg.MsgData.Type, item.InMsg.MsgData.Text)
		result = append(result, IncomingTransaction{
			Hash:      txHash,
			Source:    source,
			ValueNano: valueNano,
			Memo:      memo,
		})
	}

	return result, nil
}

func extractMemo(message string, msgDataType string, msgDataText string) string {
	trimmed := strings.TrimSpace(message)
	if trimmed != "" {
		return trimmed
	}
	if msgDataType == "msg.dataText" && msgDataText != "" {
		decoded, err := base64.StdEncoding.DecodeString(msgDataText)
		if err == nil {
			return strings.TrimSpace(string(decoded))
		}
	}
	return ""
}
