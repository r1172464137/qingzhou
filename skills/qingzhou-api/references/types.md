# TypeScript Type Definitions

Times are in ms, traffic is in bytes. `0` means never / unlimited. The answers contain more fields than listed here.

## API Response Envelope

```typescript
interface APIResponse<T = unknown> {
  code: number;      // 0 = success
  msg: string;       // Chinese; with code 0 anything but 操作成功 is a warning
  ts: number;        // Unix timestamp in milliseconds
  data?: T;          // Absent when a call returns nothing
}

interface BatchResult {
  successCount: number;
  failCount: number;
  failures?: { id: number; name?: string; reason: string }[];
}
```

## Member

```typescript
interface Member {
  id: number;
  username: string;
  roleId: 0 | 2;            // 0 = administrator, 2 = member
  enabled: boolean;
  subscriptionIds: number[];
}

// POST /api/v1/member/list
interface MemberList {
  items: Member[];
  selfId: number;
  adminPasswordDisabled: boolean;
}

interface MemberCreateRequest {
  username: string;
  password: string;
  roleId?: 0 | 2;
  subscriptionIds?: number[];
}

interface MemberUpdateRequest {
  id: number;
  enabled: boolean;
  subscriptionIds: number[];   // The complete new list
  username?: string;
  password?: string;
  original?: { enabled: boolean; subscriptionIds: number[] };
}
```

## Subscription

```typescript
interface Subscription {
  id: number;
  name: string;
  path: string;                // Link = panel address + path
  groupIds: number[];
  userId: number;              // 0 = not assigned
  userName?: string;
  enabled: boolean;
  active: boolean;
  overQuota: boolean;
  expireTime: number;
  trafficLimit: number;
  resetDay: number;
  uploadBytes: number;
  downloadBytes: number;
  trafficSince: number;
  nodeCount: number;
  sharedIds: number[];
  options: object;
  remark: string;
  createdTime: number;
  updatedTime: number;         // Send back as expectedTime
}

interface SubscriptionCreateRequest {
  name: string;
  groupIds: number[];
  assignTo?: number;
  trafficLimit?: number;
  resetDay?: number;           // 0-28
  expireTime?: number;
  enabled?: boolean;
  remark?: string;
  options?: object;
}

interface SubscriptionAssignRequest {
  id: number;
  userId: number;              // Present owner
  expectedTime: number;
  assignTo?: number;           // 0 = take away
  terms?: { trafficLimit: number; expireTime: number; resetDay: number };
  enabled?: boolean;
  reset?: boolean;             // With terms or when assigning: set the used traffic to zero
}

interface NodeGroup {
  id: number;
  name: string;
  sourceAll: boolean;
  inboundIds: number[];
  sourceIds: number[];
  options: object;
  nodeCount: number;
  subscriptions: { id: number; name: string }[];
  updatedTime: number;
}

// POST /api/v1/subscription/traffic/summary
interface TrafficSummary {
  items: {
    id: number;
    name: string;
    userName: string;
    up: number;
    down: number;
    hasData: boolean;
    estimated: boolean;
    coverage: string;
  }[];
  up: number;
  down: number;
}
```

## Policy

```typescript
interface RoutePolicy {
  id: number;
  name: string;
  outboundId: number;          // 0 = direct
  splitRules: SplitRule[];
  memberIds: number[];
  updatedTime: number;
}

interface SplitRule {
  // Targets: one has to match
  categories?: string[];
  domains?: string[];
  fullDomains?: string[];
  keywords?: string[];
  regexps?: string[];
  geosite?: string[];
  geoip?: string[];
  ips?: string[];
  allTargets?: boolean;
  // Conditions: all have to match
  memberScope?: "all" | "selected";
  memberIds?: number[];
  inboundScope?: "all" | "selected";
  inboundIds?: number[];
  network?: "tcp" | "udp";
  ports?: string;              // "443" or "25,8000-8100"
  protocols?: ("http" | "tls" | "quic" | "bittorrent")[];
  sources?: string[];
  sourcePorts?: string;

  action: "direct" | "block" | "proxy";
  outboundId?: number;         // For proxy
  disabled?: boolean;
  remark?: string;
}
```

## Server

```typescript
interface Node {
  id: number;
  name: string;
  status: 0 | 1;               // 1 = online
  version: string | null;
  serverIp: string;
  serverIpV4: string | null;
  serverIpV6: string | null;
  extraIPs: string | null;
  port: string;                // "1000-65535"
  remark: string | null;
  expiryTime: number | null;
  renewalCycle: "month" | "quarter" | "year" | null;
  isRemote: 0 | 1;             // 1 = shared by another panel
  forwardMode: "agent" | "nftables";
  inx: number;
}
```

## Tunnel

```typescript
interface TunnelServer {
  nodeId: number;
  protocol?: "tls" | "wss" | "tcp" | "mtls" | "mwss" | "mtcp" | "kcp";
  strategy?: "round" | "rand" | "fifo";
  port?: number;               // When creating, 0 = pick one
}

interface Tunnel {
  id: number;
  name: string;
  type: 1 | 2;                 // 1 = port forward, 2 = tunnel
  status: 0 | 1;
  inIp: string;
  ipPreference: "" | "v4" | "v6";
  inNodeId: TunnelServer[];
  chainNodes: TunnelServer[][];
  outNodeId: TunnelServer[];
  createdTime: number;
}

interface TunnelCreateRequest {
  name: string;
  type?: 1 | 2;
  inNodeId: TunnelServer[];
  chainNodes?: TunnelServer[][];
  outNodeId?: TunnelServer[];  // Required for type 2
  ipPreference?: "" | "v4" | "v6";
}
```

## Forward

```typescript
interface Forward {
  id: number;
  name: string;
  tunnelId: number;
  tunnelName: string;
  inIp: string;                // Entry address with port
  inPort: number;
  remoteAddr: string;
  strategy: "fifo" | "round" | "rand" | "hash";
  status: 0 | 1;               // 1 = running, 0 = paused
  inFlow: number;              // Upload
  outFlow: number;             // Download
  userId: number;
  userName: string;
  createdTime: number;
}

interface ForwardCreateRequest {
  name: string;
  tunnelId: number;
  remoteAddr: string;
  strategy?: string;
  inPort?: number;
}
```

## Share

```typescript
interface PeerShare {
  id: number;
  name: string;
  nodeId: number;
  token: string;
  maxBandwidth: number;        // Traffic limit
  currentFlow: number;
  expiryTime: number;
  portRangeStart: number;
  portRangeEnd: number;
  allowedDomains: string;
  allowedIps: string;
  isActive: 0 | 1;
  createdTime: number;
}
```

A client that uses these types: [http-client](examples/http-client.md#nodejs--typescript).
