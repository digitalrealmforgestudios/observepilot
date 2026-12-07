"use client";

// Web SSH terminal API. The browser gets a single-use ticket from the
// Platform API, then opens the terminal WebSocket directly to the API
// (the dashboard's /api proxy cannot carry WebSockets).

import { api, apiText, type Query } from "@/lib/api/client";

export interface TerminalConfig {
  enabled: boolean;
  recorded: boolean;
  idle_timeout_seconds: number;
  max_duration_seconds: number;
}

export interface TerminalCredential {
  server_id: string;
  configured: boolean;
  host?: string;
  port?: number;
  username?: string;
  auth_type?: "password" | "key";
  host_key_fingerprint?: string;
  updated_by?: string;
  updated_at?: string;
}

export interface PutTerminalCredential {
  host: string;
  port: number;
  username: string;
  auth_type: "password" | "key";
  password?: string;
  private_key?: string;
  passphrase?: string;
  reset_host_key?: boolean;
}

export interface TestCredentialResult {
  ok: boolean;
  stage: "ok" | "validate" | "connect" | "host_key" | "auth";
  message: string;
  address: string;
  host_key_fingerprint?: string;
  latency_ms: number;
}

export interface TerminalTicket {
  session_id: string;
  ticket: string;
  websocket_url: string;
  expires_at: string;
  recorded: boolean;
}

export interface TerminalSession {
  id: string;
  server_id: string;
  server_name: string;
  user: string;
  username: string;
  address: string;
  status: "active" | "closed" | "failed" | "pending";
  client_ip?: string;
  recorded: boolean;
  recording_bytes: number;
  exit_code?: number;
  error?: string;
  created_at: string;
  started_at?: string;
  ended_at?: string;
}

/** Text frames of the terminal WebSocket. */
export interface TerminalControl {
  type: "ready" | "exit" | "error" | "resize" | "ping";
  cols?: number;
  rows?: number;
  code?: number;
  message?: string;
  address?: string;
  username?: string;
  recorded?: boolean;
}

export const getCredential = (serverId: string, scope: Query) => api<TerminalCredential>(`/servers/${serverId}/terminal/credential`, { query: scope });

export const putCredential = (serverId: string, body: PutTerminalCredential, scope: Query) =>
  api<TerminalCredential>(`/servers/${serverId}/terminal/credential`, { method: "PUT", body, query: scope });

export const testCredential = (serverId: string, body: PutTerminalCredential, scope: Query) =>
  api<TestCredentialResult>(`/servers/${serverId}/terminal/credential/test`, { method: "POST", body, query: scope });

export const deleteCredential = (serverId: string, scope: Query) => api<void>(`/servers/${serverId}/terminal/credential`, { method: "DELETE", query: scope });

export const openSession = (serverId: string, cols: number, rows: number, scope: Query) =>
  api<TerminalTicket>(`/servers/${serverId}/terminal/sessions`, { method: "POST", body: { cols, rows }, query: scope });

export const getRecording = (sessionId: string, scope: Query) => apiText(`/terminal/sessions/${sessionId}/recording`, scope);
