# HTTP Client Examples

Complete, runnable examples for various languages.

## Bash / curl

### Complete Script with Auto-Login

```bash
#!/bin/bash
set -e

# Configuration
BASE_URL="${QINGZHOU_BASE_URL:?QINGZHOU_BASE_URL not set}"
USERNAME="${QINGZHOU_USERNAME:?QINGZHOU_USERNAME not set}"
PASSWORD="${QINGZHOU_PASSWORD:?QINGZHOU_PASSWORD not set}"

# Login and get token
echo "Logging in..."
LOGIN_RESPONSE=$(curl -s -X POST "${BASE_URL}/api/v1/user/login" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"${USERNAME}\",\"password\":\"${PASSWORD}\"}")

TOKEN=$(echo "$LOGIN_RESPONSE" | jq -r '.data.token // empty')

if [ -z "$TOKEN" ]; then
  echo "Login failed: $(echo "$LOGIN_RESPONSE" | jq -r '.msg')"
  exit 1
fi

echo "Logged in successfully"

# API call helper
api_call() {
  local endpoint="$1"
  local data="$2"

  curl -s -X POST "${BASE_URL}${endpoint}" \
    -H "Authorization: ${TOKEN}" \
    -H "Content-Type: application/json" \
    -d "$data"
}

# Examples
echo "=== Servers ==="
api_call "/api/v1/node/list" '{}' | jq '.data[] | {name, online: (.status == 1)}'

echo "=== Forwards ==="
api_call "/api/v1/forward/list" '{}' | jq '.data[] | {name, tunnel: .tunnelName, entry: .inIp, target: .remoteAddr}'

echo "=== Members ==="
api_call "/api/v1/member/list" '{}' | jq '.data.items[] | {id, username, enabled, subscriptionIds}'
```

### Create Forward Script

```bash
#!/bin/bash
BASE_URL="${QINGZHOU_BASE_URL}"
TOKEN="${QINGZHOU_TOKEN}"  # Pre-obtained token

create_forward() {
  local name="$1"
  local tunnel_id="$2"
  local remote_addr="$3"
  
  curl -s -X POST "${BASE_URL}/api/v1/forward/create" \
    -H "Authorization: ${TOKEN}" \
    -H "Content-Type: application/json" \
    -d "{
      \"name\": \"${name}\",
      \"tunnelId\": ${tunnel_id},
      \"remoteAddr\": \"${remote_addr}\",
      \"strategy\": \"fifo\"
    }" | jq '.'
}

# Usage: ./create-forward.sh "my-web" 1 "192.168.1.100:80"
create_forward "$@"
```

---

## Python

### Complete Client Class

```python
#!/usr/bin/env python3
"""Qingzhou API Client"""

import os
import requests
from typing import Optional, Any, Dict, List

class QingzhouError(Exception):
    """Qingzhou API Error"""
    def __init__(self, code: int, message: str):
        self.code = code
        self.message = message
        super().__init__(message)

class QingzhouClient:
    """Qingzhou API Client with auto-login"""
    
    def __init__(
        self, 
        base_url: Optional[str] = None,
        username: Optional[str] = None,
        password: Optional[str] = None
    ):
        self.base_url = base_url or os.environ.get("QINGZHOU_BASE_URL")
        self.username = username or os.environ.get("QINGZHOU_USERNAME")
        self.password = password or os.environ.get("QINGZHOU_PASSWORD")
        
        if not all([self.base_url, self.username, self.password]):
            raise ValueError("Missing credentials. Set QINGZHOU_BASE_URL, QINGZHOU_USERNAME, QINGZHOU_PASSWORD")
        
        self.token: Optional[str] = None
    
    def _login(self) -> None:
        """Authenticate and store token"""
        resp = requests.post(
            f"{self.base_url}/api/v1/user/login",
            headers={"Content-Type": "application/json"},
            json={"username": self.username, "password": self.password}
        )
        result = resp.json()
        
        if result["code"] != 0:
            raise QingzhouError(result["code"], result["msg"])
        
        self.token = result["data"]["token"]
    
    def _headers(self) -> Dict[str, str]:
        """Get request headers with auth"""
        headers = {"Content-Type": "application/json"}
        if self.token:
            headers["Authorization"] = self.token  # NO "Bearer " prefix!
        return headers
    
    def request(self, endpoint: str, data: Any = None, retry: bool = True) -> Any:
        """Make authenticated API request"""
        if not self.token:
            self._login()
        
        resp = requests.post(
            f"{self.base_url}{endpoint}",
            headers=self._headers(),
            json=data or {}
        )
        if resp.status_code == 404:
            raise QingzhouError(404, "Unknown address, or QINGZHOU_PLAIN_API is off")
        result = resp.json()
        
        if result["code"] == 0:
            if result["msg"] != "操作成功":
                print(f"Warning: {result['msg']}")
            return result.get("data")
        
        if result["code"] == 401 and retry:
            # Token expired, retry once
            self.token = None
            return self.request(endpoint, data, retry=False)
        
        raise QingzhouError(result["code"], result["msg"])
    
    # Convenience methods
    
    def list_servers(self) -> List[Dict]:
        """List all servers"""
        return self.request("/api/v1/node/list")
    
    def list_forwards(self) -> List[Dict]:
        """List forwards"""
        return self.request("/api/v1/forward/list")

    def list_members(self) -> List[Dict]:
        """List accounts"""
        return self.request("/api/v1/member/list")["items"]

    def list_subscriptions(self) -> List[Dict]:
        """List subscriptions"""
        return self.request("/api/v1/subscription/list")["items"]

    def extend_subscription(self, subscription_id: int, expire_time: int) -> Dict:
        """Give a subscription another expiry (ms, 0 = never)"""
        sub = next(s for s in self.list_subscriptions() if s["id"] == subscription_id)
        return self.request("/api/v1/subscription/assign", {
            "id": sub["id"],
            "userId": sub["userId"],
            "expectedTime": sub["updatedTime"],
            "terms": {
                "trafficLimit": sub["trafficLimit"],
                "expireTime": expire_time,
                "resetDay": sub["resetDay"],
            },
        })

    def assign_policy(self, user_id: int, policy_id: int, confirm: bool = False) -> None:
        """Give an account another policy (0 = none)"""
        self.request("/api/v1/route-policy/assign", {
            "userId": user_id,
            "policyId": policy_id,
            "confirmRemoval": confirm,
        })
    
    def create_forward(
        self, 
        name: str, 
        tunnel_id: int, 
        remote_addr: str,
        strategy: str = "fifo",
    ) -> None:
        """Create a forward. Its id and port are in list_forwards()"""
        self.request("/api/v1/forward/create", {
            "name": name,
            "tunnelId": tunnel_id,
            "remoteAddr": remote_addr,
            "strategy": strategy,
        })
    
    def pause_forward(self, forward_id: int) -> None:
        """Pause a forward"""
        self.request("/api/v1/forward/pause", {"id": forward_id})
    
    def resume_forward(self, forward_id: int) -> None:
        """Resume a forward"""
        self.request("/api/v1/forward/resume", {"id": forward_id})
    
    def delete_forward(self, forward_id: int) -> None:
        """Delete a forward"""
        self.request("/api/v1/forward/delete", {"id": forward_id})


# Usage example
if __name__ == "__main__":
    client = QingzhouClient()
    
    # List forwards with traffic
    print("Forwards:")
    for fwd in client.list_forwards():
        print(f"  {fwd['name']}: {fwd['inIp']} → {fwd['remoteAddr']}")
        print(f"    Traffic: {fwd['inFlow'] / 1e9:.2f}GB ↑ / {fwd['outFlow'] / 1e9:.2f}GB ↓")

    # List subscriptions with their use
    print("Subscriptions:")
    for sub in client.list_subscriptions():
        used = (sub["uploadBytes"] + sub["downloadBytes"]) / 1e9
        print(f"  {sub['name']} ({sub.get('userName', '-')}): {used:.2f}GB")
```

---

## Node.js / TypeScript

### Complete Client Class

```typescript
// qingzhou-client.ts
interface APIResponse<T = unknown> {
  code: number;
  msg: string;
  data?: T;
  ts: number;
}

class QingzhouError extends Error {
  constructor(public code: number, message: string) {
    super(message);
    this.name = "QingzhouError";
  }
}

// The other types are in ../types.md
interface Node {
  id: number;
  name: string;
  status: number;
  serverIp: string;
}

interface Forward {
  id: number;
  name: string;
  tunnelId: number;
  tunnelName: string;
  inIp: string;
  inPort: number;
  remoteAddr: string;
  status: number;
  inFlow: number;
  outFlow: number;
}

interface Member {
  id: number;
  username: string;
  roleId: number;
  enabled: boolean;
  subscriptionIds: number[];
}

class QingzhouClient {
  private baseUrl: string;
  private username: string;
  private password: string;
  private token?: string;

  constructor(options?: {
    baseUrl?: string;
    username?: string;
    password?: string;
  }) {
    this.baseUrl = options?.baseUrl ?? process.env.QINGZHOU_BASE_URL ?? "";
    this.username = options?.username ?? process.env.QINGZHOU_USERNAME ?? "";
    this.password = options?.password ?? process.env.QINGZHOU_PASSWORD ?? "";

    if (!this.baseUrl || !this.username || !this.password) {
      throw new Error("Missing credentials. Set QINGZHOU_BASE_URL, QINGZHOU_USERNAME, QINGZHOU_PASSWORD");
    }
  }

  private async login(): Promise<void> {
    const res = await fetch(`${this.baseUrl}/api/v1/user/login`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        username: this.username,
        password: this.password,
      }),
    });

    const result: APIResponse<{ token: string }> = await res.json();
    if (result.code !== 0) {
      throw new QingzhouError(result.code, result.msg);
    }

    this.token = result.data!.token;
  }

  private async request<T>(endpoint: string, data?: object, retry = true): Promise<T> {
    if (!this.token) {
      await this.login();
    }

    const res = await fetch(`${this.baseUrl}${endpoint}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: this.token!, // NO "Bearer " prefix!
      },
      body: JSON.stringify(data ?? {}),
    });

    if (res.status === 404) {
      throw new QingzhouError(404, "Unknown address, or QINGZHOU_PLAIN_API is off");
    }
    const result: APIResponse<T> = await res.json();

    if (result.code === 0) {
      if (result.msg !== "操作成功") console.warn(result.msg);
      return result.data!;
    }

    if (result.code === 401 && retry) {
      // Token expired, retry once
      this.token = undefined;
      return this.request<T>(endpoint, data, false);
    }

    throw new QingzhouError(result.code, result.msg);
  }

  // Convenience methods

  async listNodes(): Promise<Node[]> {
    return this.request("/api/v1/node/list");
  }

  async listForwards(): Promise<Forward[]> {
    return this.request("/api/v1/forward/list");
  }

  async listMembers(): Promise<Member[]> {
    return (await this.request<{ items: Member[] }>("/api/v1/member/list")).items;
  }

  async renameMember(member: Member, username: string): Promise<void> {
    await this.request("/api/v1/member/update", {
      id: member.id,
      username,
      enabled: member.enabled,
      subscriptionIds: member.subscriptionIds,
    });
  }

  // Its id and port are in listForwards() afterwards
  async createForward(options: {
    name: string;
    tunnelId: number;
    remoteAddr: string;
    strategy?: "fifo" | "round" | "rand" | "hash";
  }): Promise<void> {
    await this.request("/api/v1/forward/create", {
      name: options.name,
      tunnelId: options.tunnelId,
      remoteAddr: options.remoteAddr,
      strategy: options.strategy ?? "fifo",
    });
  }

  async pauseForward(id: number): Promise<void> {
    await this.request("/api/v1/forward/pause", { id });
  }

  async resumeForward(id: number): Promise<void> {
    await this.request("/api/v1/forward/resume", { id });
  }

  async deleteForward(id: number): Promise<void> {
    await this.request("/api/v1/forward/delete", { id });
  }
}

export { QingzhouClient, QingzhouError };

// Usage
async function main() {
  const client = new QingzhouClient();

  // List servers
  console.log("Servers:");
  const nodes = await client.listNodes();
  for (const node of nodes) {
    console.log(`  ${node.name}: ${node.status ? "Online" : "Offline"}`);
  }

  // List forwards
  console.log("\nForwards:");
  const forwards = await client.listForwards();
  for (const fwd of forwards) {
    console.log(`  ${fwd.name}: ${fwd.inIp} → ${fwd.remoteAddr}`);
  }
}

main().catch(console.error);
```

---

## Go

### Complete Client Package

```go
// qingzhou/client.go
package qingzhou

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
)

type Client struct {
	BaseURL  string
	Username string
	Password string
	Token    string
}

type Response struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
	TS   int64           `json:"ts"`
}

type QingzhouError struct {
	Code    int
	Message string
}

func (e *QingzhouError) Error() string {
	return fmt.Sprintf("Qingzhou error %d: %s", e.Code, e.Message)
}

func NewClient() *Client {
	return &Client{
		BaseURL:  os.Getenv("QINGZHOU_BASE_URL"),
		Username: os.Getenv("QINGZHOU_USERNAME"),
		Password: os.Getenv("QINGZHOU_PASSWORD"),
	}
}

func (c *Client) Login() error {
	payload := map[string]string{
		"username": c.Username,
		"password": c.Password,
	}
	
	var result struct {
		Code int `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	
	if err := c.request("/api/v1/user/login", payload, &result); err != nil {
		return err
	}
	
	if result.Code != 0 {
		return &QingzhouError{Code: result.Code, Message: result.Msg}
	}
	
	c.Token = result.Data.Token
	return nil
}

func (c *Client) Request(endpoint string, data interface{}, result interface{}) error {
	// Auto-login if no token
	if c.Token == "" {
		if err := c.Login(); err != nil {
			return err
		}
	}
	return c.request(endpoint, data, result)
}

func (c *Client) request(endpoint string, data interface{}, result interface{}) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	
	req, err := http.NewRequest("POST", c.BaseURL+endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", c.Token) // NO "Bearer " prefix!
	}
	
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	
	return json.Unmarshal(respBody, result)
}

// Convenience methods

func (c *Client) ListNodes() ([]map[string]interface{}, error) {
	var result struct {
		Code int                      `json:"code"`
		Msg  string                   `json:"msg"`
		Data []map[string]interface{} `json:"data"`
	}
	
	if err := c.Request("/api/v1/node/list", map[string]interface{}{}, &result); err != nil {
		return nil, err
	}
	
	if result.Code != 0 {
		return nil, &QingzhouError{Code: result.Code, Message: result.Msg}
	}
	
	return result.Data, nil
}

// CreateForward returns nothing: the new id and port are in forward/list.
func (c *Client) CreateForward(name string, tunnelID int, remoteAddr string) error {
	payload := map[string]interface{}{
		"name":       name,
		"tunnelId":   tunnelID,
		"remoteAddr": remoteAddr,
		"strategy":   "fifo",
	}
	
	var result Response
	if err := c.Request("/api/v1/forward/create", payload, &result); err != nil {
		return err
	}
	
	if result.Code != 0 {
		return &QingzhouError{Code: result.Code, Message: result.Msg}
	}
	
	return nil
}

// Usage example
func Example() {
	client := NewClient()
	
	nodes, err := client.ListNodes()
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	
	for _, node := range nodes {
		fmt.Printf("Server: %v (status: %v)\n", node["name"], node["status"])
	}
	
	if err := client.CreateForward("my-forward", 1, "192.168.1.100:80"); err != nil {
		fmt.Println("Error:", err)
	}
}
```
