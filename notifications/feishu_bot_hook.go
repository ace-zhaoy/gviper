package notifications

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var feishuClient = &http.Client{Timeout: 10 * time.Second}

type FeishuBotHook struct {
	webhookAddr    string
	mu             sync.RWMutex
	payloadBuilder func(configName string, err error) io.Reader
}

func NewFeishuBotHook(webhookAddr string) *FeishuBotHook {
	return &FeishuBotHook{
		webhookAddr: webhookAddr,
	}
}

func (f *FeishuBotHook) SetPayloadBuilder(payloadBuilder func(configName string, err error) io.Reader) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payloadBuilder = payloadBuilder
}

func (f *FeishuBotHook) buildPayload(configName string, cause error) (io.Reader, error) {
	f.mu.RLock()
	build := f.payloadBuilder
	f.mu.RUnlock()
	if build != nil {
		return build(configName, cause), nil
	}

	payload, err := json.Marshal(map[string]any{
		"msg_type": "text",
		"content":  map[string]string{"text": fmt.Sprintf("Config %s reload failed: %v", configName, cause)},
	})
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(payload), nil
}

func (f *FeishuBotHook) Notify(configName string, cause error) {
	body, err := f.buildPayload(configName, cause)
	if err != nil {
		log.Printf("feishu bot notify failed: %v", err)
		return
	}
	resp, err := feishuClient.Post(f.webhookAddr, "application/json", body)
	if err != nil {
		// The webhook URL contains the bot token.
		if requestErr, ok := err.(*url.Error); ok {
			err = requestErr.Err
		}
		log.Printf("feishu bot notify failed: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("feishu bot notify failed: %v", resp.StatusCode)
		return
	}
	type Result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	var result Result
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		log.Printf("feishu bot notify failed: %v", err)
		return
	}
	if result.Code != 0 {
		log.Printf("feishu bot notify failed: %v %v", result.Code, result.Msg)
		return
	}
}
