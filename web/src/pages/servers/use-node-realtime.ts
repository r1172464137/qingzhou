import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import axios from "axios";

import { issueRealtimeTicket } from "@/api";
import { RealtimeSocket } from "@/api/gateway";
import { IS_DEMO, startDemoRealtime } from "@/demo";
import {
  getAdminFlag,
  getToken,
  SESSION_STORAGE_KEYS,
  SESSION_UPDATED_EVENT,
} from "@/utils/session";

export interface NodeRealtimeMessage {
  id?: string | number;
  type?: string;
  data?: unknown;
  message?: string;
}

interface UseNodeRealtimeOptions {
  onMessage?: (message: NodeRealtimeMessage) => void;
  onMessages?: (messages: NodeRealtimeMessage[]) => void;
  enabled?: boolean;
}

const MAX_STANDARD_RECONNECT_ATTEMPTS = 5;
const STANDARD_RECONNECT_DELAY_MS = 3000;
const MAX_STANDARD_RECONNECT_DELAY_MS = 15000;
const FALLBACK_RECONNECT_DELAY_MS = 30000;
/** Kept open this long after the last page leaves, so switching back reuses it. */
const LINGER_MS = 60_000;
/** A first connection quicker than this shows no "connecting" notice. */
const QUIET_CONNECT_MS = 2000;
/**
 * Messages are handed to the pages at most this often. Each message used to
 * re-render the whole node list (every node reports every few seconds, and a
 * new connection replays all of them at once); delivered together, React
 * renders once per batch.
 */
const FLUSH_INTERVAL_MS = 1000;
/** The first batch after a quiet spell goes out this soon. */
const FIRST_FLUSH_MS = 50;
/** The panel sends a ping every 15 s. After this long without any the line is
 * dead, which a browser may take many minutes to notice by itself. */
const SILENCE_MS = 45_000;

// One connection is shared by every page that shows live node data, so
// switching between them does not reconnect.

interface RealtimeState {
  connected: boolean;
  connecting: boolean;
  /** Connecting for the first time and not yet slow enough to mention. */
  starting: boolean;
  usingPollingFallback: boolean;
}

let state: RealtimeState = {
  connected: false,
  connecting: false,
  starting: false,
  usingPollingFallback: false,
};
const stateListeners = new Set<() => void>();
const handlers = new Set<(messages: NodeRealtimeMessage[]) => void>();

let socket: RealtimeSocket | null = null;
let generation = 0;
let attempts = 0;
let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let lingerTimer: ReturnType<typeof setTimeout> | null = null;
let quietTimer: ReturnType<typeof setTimeout> | null = null;
let queue: NodeRealtimeMessage[] = [];
let flushTimer: ReturnType<typeof setTimeout> | null = null;
let lastFlush = 0;
let lastHeard = 0;
let watchdog: ReturnType<typeof setInterval> | null = null;

function flush() {
  flushTimer = null;
  lastFlush = Date.now();
  const batch = queue;

  queue = [];
  // One task: React batches every handler's state updates into one render.
  handlers.forEach((handler) => handler(batch));
}

function enqueue(m: NodeRealtimeMessage) {
  queue.push(m);
  if (flushTimer) return;
  const wait = Math.max(
    FIRST_FLUSH_MS,
    lastFlush + FLUSH_INTERVAL_MS - Date.now(),
  );

  flushTimer = setTimeout(flush, wait);
}

function setState(patch: Partial<RealtimeState>) {
  state = { ...state, ...patch };
  stateListeners.forEach((l) => l());
}

function clearTimer(t: ReturnType<typeof setTimeout> | null) {
  if (t) clearTimeout(t);

  return null;
}

function dropSocket() {
  if (watchdog) clearInterval(watchdog);
  watchdog = null;
  if (!socket) return;
  socket.onopen = null;
  socket.onmessage = null;
  socket.onclose = null;
  socket.close();
  socket = null;
}

function closeSocket() {
  generation += 1;
  reconnectTimer = clearTimer(reconnectTimer);
  quietTimer = clearTimer(quietTimer);
  flushTimer = clearTimer(flushTimer);
  queue = [];
  attempts = 0;
  dropSocket();
  setState({
    connected: false,
    connecting: false,
    starting: false,
    usingPollingFallback: false,
  });
}

function scheduleReconnect() {
  dropSocket();
  quietTimer = clearTimer(quietTimer);
  attempts += 1;
  const exhausted = attempts >= MAX_STANDARD_RECONNECT_ATTEMPTS;

  setState({
    connected: false,
    connecting: false,
    starting: false,
    usingPollingFallback: exhausted,
  });
  if (handlers.size === 0) return;
  const delay = exhausted
    ? FALLBACK_RECONNECT_DELAY_MS
    : Math.min(
        STANDARD_RECONNECT_DELAY_MS * attempts,
        MAX_STANDARD_RECONNECT_DELAY_MS,
      );

  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    void openSocket();
  }, delay);
}

async function openSocket() {
  if (socket || state.connecting || !getToken() || !getAdminFlag()) return;
  const pendingGeneration = generation;
  const first = attempts === 0;

  setState({ connecting: true, starting: first });
  if (first) {
    quietTimer = clearTimer(quietTimer);
    quietTimer = setTimeout(() => {
      quietTimer = null;
      setState({ starting: false });
    }, QUIET_CONNECT_MS);
  }

  const result = await issueRealtimeTicket();

  if (generation !== pendingGeneration) return;
  if (result.code !== 0) {
    scheduleReconnect();

    return;
  }

  const ws = new RealtimeSocket(
    axios.defaults.baseURL || "/api/v1/",
    result.data.ticket,
  );

  socket = ws;
  lastHeard = Date.now();
  watchdog = setInterval(() => {
    if (Date.now() - lastHeard > SILENCE_MS) scheduleReconnect();
  }, 5000);

  ws.onopen = () => {
    attempts = 0;
    lastHeard = Date.now();
    quietTimer = clearTimer(quietTimer);
    setState({
      connected: true,
      connecting: false,
      starting: false,
      usingPollingFallback: false,
    });
  };
  ws.onmessage = (data) => {
    lastHeard = Date.now();
    try {
      const parsed = JSON.parse(data);

      if (parsed && typeof parsed === "object" && parsed.type !== "ping") {
        enqueue(parsed as NodeRealtimeMessage);
      }
    } catch {}
  };
  ws.onclose = scheduleReconnect;
}

function sessionChanged() {
  closeSocket();
  if (handlers.size > 0) void openSocket();
}

window.addEventListener(SESSION_UPDATED_EVENT, sessionChanged);
window.addEventListener("storage", (event) => {
  if (event.key === SESSION_STORAGE_KEYS.token || event.key === null) {
    sessionChanged();
  }
});

function subscribe(
  handler: (messages: NodeRealtimeMessage[]) => void,
): () => void {
  handlers.add(handler);
  lingerTimer = clearTimer(lingerTimer);
  if (!reconnectTimer) void openSocket();

  return () => {
    handlers.delete(handler);
    if (handlers.size > 0) return;
    lingerTimer = clearTimer(lingerTimer);
    lingerTimer = setTimeout(() => {
      lingerTimer = null;
      if (handlers.size === 0) closeSocket();
    }, LINGER_MS);
  };
}

function subscribeState(listener: () => void) {
  stateListeners.add(listener);

  return () => {
    stateListeners.delete(listener);
  };
}

const getState = () => state;
const inactiveState = { ...state };
const getInactiveState = () => inactiveState;
const subscribeInactive = () => () => {};

export const useNodeRealtime = ({
  onMessage,
  onMessages,
  enabled = true,
}: UseNodeRealtimeOptions) => {
  const handlersRef = useRef({ onMessage, onMessages });
  const shared = useSyncExternalStore(
    enabled ? subscribeState : subscribeInactive,
    enabled ? getState : getInactiveState,
  );
  // A page that subscribes while the shared socket is already open has
  // nothing to wait for; until its effect runs, report the shared state.
  const [subscribed, setSubscribed] = useState(false);

  useEffect(() => {
    handlersRef.current = { onMessage, onMessages };
  }, [onMessage, onMessages]);

  useEffect(() => {
    if (!enabled) return;
    // The online demo has no server to stream from.
    const deliver = (messages: NodeRealtimeMessage[]) => {
      if (handlersRef.current.onMessages) {
        handlersRef.current.onMessages(messages);
      } else {
        messages.forEach((message) => handlersRef.current.onMessage?.(message));
      }
    };

    if (IS_DEMO) return startDemoRealtime((message) => deliver([message]));
    const unsubscribe = subscribe(deliver);

    setSubscribed(true);

    return () => {
      unsubscribe();
      setSubscribed(false);
    };
  }, [enabled]);

  if (IS_DEMO) {
    // The demo shows the nodes as connected (it has no live stream).
    return {
      wsConnected: true,
      wsConnecting: false,
      wsStarting: false,
      usingPollingFallback: false,
    };
  }

  // Before the first subscribe nothing has started yet: treat it as the
  // quiet start rather than as a dropped connection.
  const starting = shared.starting || (!subscribed && !shared.connected);

  return {
    wsConnected: shared.connected,
    wsConnecting: shared.connecting && !shared.starting,
    /** Connecting for the first time; not worth a notice yet. */
    wsStarting: enabled && starting,
    usingPollingFallback: shared.usingPollingFallback,
  };
};
