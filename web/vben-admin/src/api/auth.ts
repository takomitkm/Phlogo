/**
 * Auth helpers for the self-contained shell.
 * The existing page API layer (src/api/phlogo.ts) reads the bearer token from
 * `window.__PHLOGO_TOKEN__`, so login here sets that global AND persists to
 * localStorage for page reloads. No backend changes are needed.
 */

const TOKEN_KEY = 'phlogo.token';

export function setToken(token: string | null): void {
  const w = window as unknown as { __PHLOGO_TOKEN__?: string };
  if (token) {
    w.__PHLOGO_TOKEN__ = token;
    localStorage.setItem(TOKEN_KEY, token);
  } else {
    delete w.__PHLOGO_TOKEN__;
    localStorage.removeItem(TOKEN_KEY);
  }
}

export function getToken(): string | null {
  const w = window as unknown as { __PHLOGO_TOKEN__?: string };
  if (w.__PHLOGO_TOKEN__) return w.__PHLOGO_TOKEN__;
  const saved = localStorage.getItem(TOKEN_KEY);
  if (saved) {
    w.__PHLOGO_TOKEN__ = saved;
    return saved;
  }
  return null;
}

export function isLoggedIn(): boolean {
  return getToken() !== null;
}

export interface LoginResp {
  token: string;
  token_type: string;
  expires_in: number;
}

export async function login(username: string, password: string): Promise<LoginResp> {
  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ username, password }),
  });
  if (res.status === 401) {
    throw new Error('用户名或密码错误');
  }
  if (!res.ok) {
    throw new Error(`登录失败: ${res.status}`);
  }
  const body = (await res.json()) as LoginResp;
  if (body.token_type !== 'bearer' || !body.token) {
    throw new Error('登录响应异常');
  }
  setToken(body.token);
  return body;
}

export async function logout(): Promise<void> {
  setToken(null);
}