/**
 * Everything the panel asks its backend goes to one address, POST /gw, with
 * method, path, token, body and answer encrypted: the network tab and the
 * proxies in between see opaque bytes. The other half, and what this does
 * and does not protect, is in panel/internal/http/gateway.
 *
 * The encryption is plain JavaScript because browsers offer crypto.subtle on
 * https and localhost only, and the panel is often opened as http://IP:port.
 *
 * VITE_PLAIN_API=1 calls the API directly instead, for debugging. The backend
 * then needs QINGZHOU_PLAIN_API=1.
 */
import { chacha20poly1305 } from "@noble/ciphers/chacha";
import { x25519 } from "@noble/curves/ed25519";
import { hkdf } from "@noble/hashes/hkdf";
import { sha256 } from "@noble/hashes/sha2";
import axios from "axios";

const PLAIN_API =
  import.meta.env.VITE_PLAIN_API === "1" ||
  import.meta.env.VITE_PLAIN_API === "true";

const API_ROOT = "/api/v1/";
const KEY_SIZE = 32;
const SALT_SIZE = 16;
const TAG_SIZE = 16;
const CHUNK_SIZE = 64 * 1024;
/** Set in a frame's length: nothing follows it. */
const LAST_FRAME = 0x80000000;
const HELLO_TIMEOUT_MS = 15_000;
const STORAGE_PREFIX = "gk:";

const encoder = new TextEncoder();
const decoder = new TextDecoder();

/** The backend's key and the secret this page shares with it. */
interface Peer {
  key: Uint8Array;
  shared: Uint8Array;
}

/** This page's own keys. */
let own: { secret: Uint8Array; key: Uint8Array } | null = null;
const peers = new Map<string, Peer>();
const hellos = new Map<string, Promise<Peer>>();

const ownKeys = () => {
  if (!own) {
    const secret = x25519.utils.randomSecretKey();

    own = { secret, key: x25519.getPublicKey(secret) };
  }

  return own;
};

/** Worded like the browser's own error, which the panel shows as "网络连接中断". */
const connectionLost = () => new TypeError("Failed to fetch");

/** Something else answered: a proxy that does not pass /gw on, or an error page. */
class NotTheGateway extends Error {
  constructor(readonly status: number) {
    super(`HTTP ${status}`);
  }

  toResponse(): Response {
    if (this.status >= 400 && this.status !== 404 && this.status !== 405) {
      return new Response(null, { status: this.status });
    }

    return new Response(
      JSON.stringify({
        code: -1,
        msg: "面板接口不可用：请确认后端已升级，且反向代理已转发 /gw",
      }),
      { status: 404, headers: { "Content-Type": "application/json" } },
    );
  }
}

const concat = (...parts: Uint8Array[]): Uint8Array => {
  const out = new Uint8Array(parts.reduce((n, part) => n + part.length, 0));
  let at = 0;

  for (const part of parts) {
    out.set(part, at);
    at += part.length;
  }

  return out;
};

const toBase64 = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes));

// ------------------------------------------------------------ the server's key

function learn(endpoint: string, key: Uint8Array): Peer {
  const peer = {
    key,
    shared: x25519.getSharedSecret(ownKeys().secret, key),
  };

  peers.set(endpoint, peer);
  try {
    localStorage.setItem(STORAGE_PREFIX + endpoint, toBase64(key));
  } catch {
    // No storage: the next page load asks again.
  }

  return peer;
}

function recall(endpoint: string): Peer | null {
  const known = peers.get(endpoint);

  if (known) return known;
  try {
    const stored = atob(localStorage.getItem(STORAGE_PREFIX + endpoint) ?? "");
    const key = Uint8Array.from(stored, (c) => c.charCodeAt(0));

    return key.length === KEY_SIZE ? learn(endpoint, key) : null;
  } catch {
    return null;
  }
}

async function readKey(endpoint: string, res: Response): Promise<Peer> {
  if (res.status !== 202) throw new NotTheGateway(res.status);
  const key = new Uint8Array(await res.arrayBuffer());

  if (key.length !== KEY_SIZE) throw new NotTheGateway(res.status);

  return learn(endpoint, key);
}

/** Asks the backend for its key; requests that start together ask once. */
function hello(endpoint: string): Promise<Peer> {
  const running = hellos.get(endpoint);

  if (running) return running;
  const abort = new AbortController();
  const timer = setTimeout(() => abort.abort(), HELLO_TIMEOUT_MS);
  const asking = fetch(endpoint, {
    method: "POST",
    body: ownKeys().key,
    signal: abort.signal,
  })
    .then((res) => readKey(endpoint, res))
    .catch((error) => {
      throw abort.signal.aborted ? connectionLost() : error;
    })
    .finally(() => {
      clearTimeout(timer);
      hellos.delete(endpoint);
    });

  hellos.set(endpoint, asking);

  return asking;
}

// ------------------------------------------------------------------- messages

const deriveKey = (peer: Peer, salt: Uint8Array, info: "c2s" | "s2c") =>
  hkdf(sha256, peer.shared, salt, info, KEY_SIZE);

const cipher = (key: Uint8Array, frame: number, last: boolean) => {
  const nonce = new Uint8Array(12);

  nonce[0] = last ? 1 : 0;
  new DataView(nonce.buffer).setUint32(8, frame);

  return chacha20poly1305(key, nonce);
};

/** The request to send, and the salt its answer builds on. */
async function seal(peer: Peer, header: object, body: Uint8Array) {
  const me = ownKeys().key;
  const requestSalt = crypto.getRandomValues(new Uint8Array(SALT_SIZE));
  const salt = concat(me, peer.key, requestSalt);
  const key = deriveKey(peer, salt, "c2s");
  const first = encoder.encode(JSON.stringify(header));
  const frames = 1 + Math.ceil(body.length / CHUNK_SIZE);
  const message = new Uint8Array(
    KEY_SIZE + SALT_SIZE + first.length + body.length + frames * (4 + TAG_SIZE),
  );
  const view = new DataView(message.buffer);
  let at = KEY_SIZE + SALT_SIZE;

  message.set(me);
  message.set(requestSalt, KEY_SIZE);
  for (let n = 0; n < frames; n += 1) {
    const plain =
      n === 0 ? first : body.subarray((n - 1) * CHUNK_SIZE, n * CHUNK_SIZE);
    const last = n === frames - 1;
    const size = plain.length + TAG_SIZE;

    view.setUint32(at, last ? size + LAST_FRAME : size);
    at += 4;
    cipher(key, n, last).encrypt(plain, message.subarray(at, at + size));
    at += size;
    // A large upload must not freeze the page.
    if (n % 64 === 63) await new Promise((next) => setTimeout(next));
  }

  return { message, salt };
}

/** Decrypts the frames of one answer, in order. */
function opener(peer: Peer, salt: Uint8Array, answerSalt: Uint8Array) {
  const key = deriveKey(peer, concat(salt, answerSalt), "s2c");
  let n = 0;

  return (sealed: Uint8Array, last: boolean) =>
    cipher(key, n++, last).decrypt(sealed);
}

/** Reads exact numbers of bytes from a stream. */
function byteReader(stream: ReadableStream<Uint8Array>) {
  const reader = stream.getReader();
  let chunk = new Uint8Array();

  return {
    async take(size: number): Promise<Uint8Array> {
      const out = new Uint8Array(size);
      let have = 0;

      while (have < size) {
        if (chunk.length === 0) {
          const { value, done } = await reader.read();

          if (done) throw connectionLost();
          chunk = value;
        }
        const part = chunk.subarray(0, size - have);

        out.set(part, have);
        have += part.length;
        chunk = chunk.subarray(part.length);
      }

      return out;
    },
    /** Reads to the end, without which the browser keeps the connection. */
    async finish() {
      while (!(await reader.read()).done);
    },
    cancel: (reason?: unknown) => reader.cancel(reason),
  };
}

/** Turns the gateway's answer back into the API's. */
async function unseal(
  res: Response,
  peer: Peer,
  salt: Uint8Array,
  signal: AbortSignal,
): Promise<Response> {
  const source = byteReader(res.body!);
  // Cut short or changed on the way; an abort keeps its own reason.
  const broken = (error: unknown) =>
    signal.aborted ? error : connectionLost();

  try {
    const open = opener(peer, salt, await source.take(SALT_SIZE));
    const next = async () => {
      const size = new DataView((await source.take(4)).buffer).getUint32(0);
      const last = size >= LAST_FRAME;

      return { plain: open(await source.take(size % LAST_FRAME), last), last };
    };
    const head = JSON.parse(decoder.decode((await next()).plain)) as {
      s: number;
      c?: string;
      z?: number;
    };
    let body = new ReadableStream<Uint8Array>({
      async pull(controller) {
        try {
          const { plain, last } = await next();

          controller.enqueue(plain);
          if (!last) return;
          // Nothing more can go wrong with the answer itself.
          await source.finish().catch(() => {});
          controller.close();
        } catch (error) {
          controller.error(broken(error));
        }
      },
      cancel: (reason) => source.cancel(reason),
    });

    if (head.z) body = body.pipeThrough(new DecompressionStream("gzip"));

    return new Response([204, 205, 304].includes(head.s) ? null : body, {
      status: head.s,
      headers: head.c ? { "Content-Type": head.c } : {},
    });
  } catch (error) {
    throw broken(error);
  }
}

/** Waits for work that other requests share, but no longer than this one may. */
const orAbort = <T>(work: Promise<T>, signal: AbortSignal): Promise<T> =>
  new Promise((resolve, reject) => {
    const stop = () =>
      reject(signal.reason ?? new DOMException("Aborted", "AbortError"));

    if (signal.aborted) stop();
    signal.addEventListener("abort", stop, { once: true });
    work
      .then(resolve, reject)
      .finally(() => signal.removeEventListener("abort", stop));
  });

const gatewayFetch: typeof fetch = async (input, init) => {
  const request = new Request(input, init);
  const { url, signal } = request;
  const at = url.indexOf(API_ROOT);

  if (at < 0) return fetch(request);
  const endpoint = `${url.slice(0, at)}/gw`;
  const header = {
    m: request.method,
    u: url.slice(at + API_ROOT.length),
    t: request.headers.get("Authorization") ?? "",
    c: request.headers.get("Content-Type") ?? "",
    z: typeof DecompressionStream === "undefined" ? 0 : 1,
  };
  const body = new Uint8Array(await request.arrayBuffer());

  try {
    // A large upload is not worth sending twice: make sure of the key first.
    let peer =
      (body.length <= CHUNK_SIZE && recall(endpoint)) ||
      (await orAbort(hello(endpoint), signal));

    for (let tries = 0; ; tries += 1) {
      const { message, salt } = await seal(peer, header, body);
      const res = await fetch(endpoint, {
        method: "POST",
        body: message,
        signal,
      });

      if (res.status === 202 && tries < 2) {
        // The backend restarted and has a new key. It could not read the
        // request, so nothing has run and it is safe to send it again.
        peer = await readKey(endpoint, res);
        continue;
      }
      if (
        res.status !== 200 ||
        res.headers.get("Content-Type") !== "application/octet-stream"
      ) {
        throw new NotTheGateway(res.status);
      }

      return await unseal(res, peer, salt, signal);
    }
  } catch (error) {
    if (error instanceof NotTheGateway) return error.toResponse();
    throw error;
  }
};

/** fetch for API addresses. */
export const apiFetch: typeof fetch = (input, init) =>
  PLAIN_API ? fetch(input, init) : gatewayFetch(input, init);

/** Sends every axios request through the gateway. */
export function installGateway() {
  if (PLAIN_API) return;
  axios.defaults.adapter = "fetch";
  axios.defaults.env = { ...axios.defaults.env, fetch: gatewayFetch };
}

// ------------------------------------------------------------------- realtime

/**
 * The realtime connection: as much of a WebSocket as the panel uses. The
 * one-time ticket travels sealed; as a subprotocol it would be readable.
 */
export class RealtimeSocket {
  onopen: (() => void) | null = null;
  onmessage: ((data: string) => void) | null = null;
  onclose: (() => void) | null = null;
  readyState: number = WebSocket.CONNECTING;
  private ws: WebSocket | null = null;

  constructor(apiBase: string, ticket: string) {
    this.connect(apiBase, ticket).catch(() => this.end());
  }

  close() {
    if (this.ws) this.ws.close();
    else this.end();
  }

  private async connect(apiBase: string, ticket: string) {
    const url = new URL(apiBase, window.location.href).href;
    const root = url.slice(0, url.indexOf(API_ROOT));
    const wsRoot = root.replace(/^http/, "ws");

    if (PLAIN_API) {
      this.attach(
        new WebSocket(`${wsRoot}/system-info`, ["realtime", ticket]),
        String,
      );

      return;
    }
    // The ticket came through the gateway just now, so its key is current.
    // Should the backend change it in between, the socket fails once, and
    // asking for the next ticket brings the new key.
    const peer = recall(`${root}/gw`) ?? (await hello(`${root}/gw`));
    const { message, salt } = await seal(peer, { t: ticket }, new Uint8Array());

    if (this.readyState !== WebSocket.CONNECTING) return;
    const query = toBase64(message)
      .replace(/\+/g, "-")
      .replace(/\//g, "_")
      .replace(/=+$/, "");
    let open: ReturnType<typeof opener> | null = null;

    this.attach(new WebSocket(`${wsRoot}/gw?${query}`), (data) => {
      const bytes = new Uint8Array(data as ArrayBuffer);

      if (open) return decoder.decode(open(bytes, false));
      open = opener(peer, salt, bytes);

      return null;
    });
  }

  private attach(ws: WebSocket, read: (data: unknown) => string | null) {
    this.ws = ws;
    ws.binaryType = "arraybuffer";
    ws.onopen = () => {
      this.readyState = WebSocket.OPEN;
      this.onopen?.();
    };
    ws.onmessage = (event) => {
      try {
        const data = read(event.data);

        if (data !== null) this.onmessage?.(data);
      } catch {
        ws.close();
      }
    };
    ws.onclose = () => this.end();
  }

  private end() {
    if (this.readyState === WebSocket.CLOSED) return;
    this.readyState = WebSocket.CLOSED;
    this.onclose?.();
  }
}
