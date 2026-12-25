package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type FederationClient struct {
	client *http.Client
}

type RemoteNodeInfo struct {
	ShareID        int64  `json:"shareId"`
	ShareName      string `json:"shareName"`
	NodeID         int64  `json:"nodeId"`
	NodeName       string `json:"nodeName"`
	ServerIP       string `json:"serverIp"`
	Status         int    `json:"status"`
	MaxBandwidth   int64  `json:"maxBandwidth"`
	CurrentFlow    int64  `json:"currentFlow"`
	ExpiryTime     int64  `json:"expiryTime"`
	PortRangeStart int    `json:"portRangeStart"`
	PortRangeEnd   int    `json:"portRangeEnd"`
	StoppedTime    int64  `json:"stoppedTime"` // 0 from older panels
	// Services is what each has carried so far, from older panels empty.
	Services []SharedService `json:"services"`
}

// SharedService is a service of the asking panel, under the name it gave it.
type SharedService struct {
	Name  string `json:"name"`
	Since int64  `json:"since"` // the totals began at zero then
	In    int64  `json:"in"`
	Out   int64  `json:"out"`
}

type RemoteTunnelResponse struct {
	TunnelID int64 `json:"tunnelId"`
}

type RuntimeReservePortRequest struct {
	ResourceKey   string `json:"resourceKey"`
	Protocol      string `json:"protocol"`
	RequestedPort int    `json:"requestedPort"`
}

type RuntimeReservePortResponse struct {
	ReservationID string `json:"reservationId"`
	BindingID     string `json:"bindingId"`
	AllocatedPort int    `json:"allocatedPort"`
}

type RuntimeTarget struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

type RuntimeApplyRoleRequest struct {
	ReservationID string          `json:"reservationId"`
	ResourceKey   string          `json:"resourceKey"`
	Role          string          `json:"role"`
	Protocol      string          `json:"protocol"`
	Strategy      string          `json:"strategy"`
	Targets       []RuntimeTarget `json:"targets"`
}

type RuntimeApplyRoleResponse struct {
	BindingID     string `json:"bindingId"`
	ReservationID string `json:"reservationId"`
	AllocatedPort int    `json:"allocatedPort"`
}

type RuntimeReleaseRoleRequest struct {
	BindingID     string `json:"bindingId"`
	ReservationID string `json:"reservationId"`
	ResourceKey   string `json:"resourceKey"`
}

type RuntimeDiagnoseRequest struct {
	IP       string `json:"ip"`
	Port     int    `json:"port"`
	Count    int    `json:"count"`
	Timeout  int    `json:"timeout"`
	Protocol string `json:"protocol"`
}

type RuntimeNodeCommandRequest struct {
	CommandType string      `json:"commandType"`
	Data        interface{} `json:"data"`
}

type RuntimeNodeCommandResponse struct {
	Type    string                 `json:"type"`
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data,omitempty"`
}

func NewFederationClient() *FederationClient {
	return &FederationClient{
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func NewFederationClientWithTimeout(timeout time.Duration) *FederationClient {
	return &FederationClient{
		client: &http.Client{
			Timeout: timeout,
		},
	}
}

func (c *FederationClient) Connect(url, token, localDomain string) (*RemoteNodeInfo, error) {
	return ask[RemoteNodeInfo](c, url, "connect", token, localDomain, nil)
}

func (c *FederationClient) CreateTunnel(url, token, localDomain, protocol string, remotePort int, target string) (*RemoteTunnelResponse, error) {
	return ask[RemoteTunnelResponse](c, url, "tunnel/create", token, localDomain, map[string]interface{}{
		"protocol":   protocol,
		"remotePort": remotePort,
		"target":     target,
	})
}

func (c *FederationClient) ReservePort(url, token, localDomain string, reqData RuntimeReservePortRequest) (*RuntimeReservePortResponse, error) {
	return ask[RuntimeReservePortResponse](c, url, "runtime/reserve-port", token, localDomain, reqData)
}

func (c *FederationClient) ApplyRole(url, token, localDomain string, reqData RuntimeApplyRoleRequest) (*RuntimeApplyRoleResponse, error) {
	return ask[RuntimeApplyRoleResponse](c, url, "runtime/apply-role", token, localDomain, reqData)
}

func (c *FederationClient) ReleaseRole(url, token, localDomain string, reqData RuntimeReleaseRoleRequest) error {
	_, err := ask[json.RawMessage](c, url, "runtime/release-role", token, localDomain, reqData)
	return err
}

func (c *FederationClient) Diagnose(url, token, localDomain string, reqData RuntimeDiagnoseRequest) (map[string]interface{}, error) {
	result, err := ask[map[string]interface{}](c, url, "runtime/diagnose", token, localDomain, reqData)
	if err != nil {
		return nil, err
	}
	if *result == nil {
		return nil, errors.New("对方面板没有返回诊断结果，请稍后再试")
	}
	return *result, nil
}

func (c *FederationClient) Command(url, token, localDomain string, reqData RuntimeNodeCommandRequest) (*RuntimeNodeCommandResponse, error) {
	return ask[RuntimeNodeCommandResponse](c, url, "runtime/command", token, localDomain, reqData)
}

// ask sends a request to another panel and returns the data of its answer.
func ask[T any](c *FederationClient, url, path, token, localDomain string, request interface{}) (*T, error) {
	var body bytes.Buffer
	if request != nil {
		if err := json.NewEncoder(&body).Encode(request); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimSuffix(url, "/")+"/api/v1/federation/"+path, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if localDomain != "" {
		req.Header.Set("X-Panel-Domain", localDomain)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, unreachable(err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, unreachable(err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, notPanel(resp.StatusCode)
	}

	var res struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(answer, &res); err != nil {
		return nil, notPanel(resp.StatusCode)
	}
	if res.Code != 0 {
		refusal := &Refusal{Msg: res.Msg}
		_ = json.Unmarshal(res.Data, refusal) // older panels give no reason
		return nil, refusal
	}
	data := new(T)
	if len(res.Data) > 0 && json.Unmarshal(res.Data, data) != nil {
		return nil, notPanel(resp.StatusCode)
	}
	return data, nil
}
