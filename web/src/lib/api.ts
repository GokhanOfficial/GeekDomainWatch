import type {
  AdminGeneralSettings,
  AdminHealth,
  AdminSmtpSettings,
  AdminTelegramSettings,
  AdminUser,
  ApiErrorBody,
  BulkCreateBody,
  BulkResult,
  CheckLog,
  CreateDomainBody,
  Domain,
  DomainDetail,
  DomainPage,
  DomainQuery,
  Me,
  NotificationItem,
  NotificationQuery,
  NotificationSettings,
  Page,
  Preferences,
  SslTarget,
  TelegramLink,
  TelegramTestResult,
  UpdateAdminSmtpBody,
  UpdateAdminTelegramBody,
  UpdateAdminUserBody,
  UpdateDomainBody,
  UpdateNotificationSettingsBody,
} from "@/types/api";

const BASE = "/api/v1";
type Method = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly loginUrl: string | null;
  readonly retryAfter: number | null;

  constructor(status: number, body: Partial<ApiErrorBody>, retryAfter: number | null = null) {
    super(body.message || body.error || `HTTP ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.code = body.error ?? "unknown";
    this.loginUrl = body.login_url ?? null;
    this.retryAfter = retryAfter;
  }
}

/** Errors that end the session view instead of failing one request. */
export function isAuthError(error: unknown): error is ApiError {
  return (
    error instanceof ApiError &&
    (error.status === 401 ||
      (error.status === 403 && (error.code === "aal2_required" || error.code === "account_disabled")))
  );
}

let session: { userId: string; csrfToken: string } | null = null;
let authListener: ((error: ApiError) => void) | null = null;

export function onAuthError(listener: ((error: ApiError) => void) | null) {
  authListener = listener;
}

/** Test hook: forget the CSRF token held in memory. */
export function resetApiSession() {
  session = null;
}

function retryAfterSeconds(response: Response, body: Record<string, unknown>): number | null {
  const details = (body.details ?? {}) as Record<string, unknown>;
  const raw = details.retry_after_secs ?? body.retry_after_secs ?? response.headers.get("Retry-After");
  const seconds = Number(raw);
  return raw != null && Number.isFinite(seconds) && seconds > 0 ? Math.ceil(seconds) : null;
}

async function send<T>(method: Method, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (method !== "GET" && session) headers["X-CSRF-Token"] = session.csrfToken;

  let response: Response;
  try {
    // Keep the default "cors" mode. With `Referrer-Policy: no-referrer`, a
    // "same-origin" mode request sends `Origin: null` and fails the CSRF check.
    response = await fetch(BASE + path, {
      method,
      headers,
      credentials: "same-origin",
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
  } catch (cause) {
    if (signal?.aborted) throw cause;
    throw new ApiError(0, { error: "network" });
  }

  const text = await response.text();
  let data: unknown;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    // A proxy error page or a login page is never a valid API answer.
    throw new ApiError(response.status, { error: "bad_response" });
  }
  if (!response.ok) {
    const errorBody = (data ?? {}) as Record<string, unknown>;
    throw new ApiError(response.status, errorBody as Partial<ApiErrorBody>, retryAfterSeconds(response, errorBody));
  }
  return data as T;
}

export async function fetchMe(signal?: AbortSignal): Promise<Me> {
  const me = await send<Me>("GET", "/me", undefined, signal);
  session = { userId: me.kratos_id, csrfToken: me.csrf_token };
  return me;
}

export async function request<T>(method: Method, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  try {
    return await send<T>(method, path, body, signal);
  } catch (error) {
    if (error instanceof ApiError && error.code === "csrf_invalid") {
      // The token is bound to the login session, so signing in again from
      // another tab rotates it. Retry once, but never as a different user.
      const previous = session?.userId;
      try {
        const me = await fetchMe(signal);
        if (previous !== undefined && me.kratos_id !== previous) {
          authListener?.(new ApiError(403, { error: "session_changed" }));
          throw error;
        }
        return await send<T>(method, path, body, signal);
      } catch (retryError) {
        if (isAuthError(retryError)) authListener?.(retryError);
        throw retryError;
      }
    }
    if (isAuthError(error)) authListener?.(error);
    throw error;
  }
}

function query(params: object): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "" && value !== null) search.set(key, String(value));
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

const PAGE_SIZE = 100;

export const api = {
  logout: () => request<{ logout_url: string }>("POST", "/auth/logout"),
  updatePreferences: (body: Preferences) => request<Preferences>("PATCH", "/me/preferences", body),
  deleteMyData: () => request<void>("DELETE", "/me/data", { confirm: "DELETE" }),

  domains: (params: DomainQuery = {}, signal?: AbortSignal) =>
    request<DomainPage>("GET", `/domains${query(params)}`, undefined, signal),
  /** The score, timeline and filter counts need the whole (quota-bounded) list. */
  async allDomains(signal?: AbortSignal): Promise<Domain[]> {
    const items: Domain[] = [];
    for (let page = 1; ; page += 1) {
      const result = await api.domains({ sort: "expiry", page, page_size: PAGE_SIZE }, signal);
      items.push(...result.items);
      if (result.items.length === 0 || items.length >= result.total) return items;
    }
  },
  domain: (id: number, signal?: AbortSignal) => request<DomainDetail>("GET", `/domains/${id}`, undefined, signal),
  createDomain: (body: CreateDomainBody) => request<Domain>("POST", "/domains", body),
  createDomains: (body: BulkCreateBody) => request<{ results: BulkResult[] }>("POST", "/domains/bulk", body),
  updateDomain: (id: number, body: UpdateDomainBody) => request<Domain>("PATCH", `/domains/${id}`, body),
  deleteDomain: (id: number) => request<void>("DELETE", `/domains/${id}`),
  checkDomain: (id: number) => request<{ status: "queued" }>("POST", `/domains/${id}/check`),
  addTarget: (id: number, body: { host: string; port: number }) =>
    request<SslTarget>("POST", `/domains/${id}/targets`, body),
  deleteTarget: (id: number, targetId: number) => request<void>("DELETE", `/domains/${id}/targets/${targetId}`),
  domainLogs: (id: number, signal?: AbortSignal) =>
    request<{ items: CheckLog[] }>("GET", `/domains/${id}/logs`, undefined, signal),

  notificationSettings: (signal?: AbortSignal) =>
    request<NotificationSettings>("GET", "/settings/notifications", undefined, signal),
  updateNotificationSettings: (body: UpdateNotificationSettingsBody) =>
    request<NotificationSettings>("PATCH", "/settings/notifications", body),
  createTelegramLink: () => request<TelegramLink>("POST", "/settings/telegram/link"),
  unlinkTelegram: () => request<void>("DELETE", "/settings/telegram"),
  testTelegram: () => request<void>("POST", "/settings/telegram/test"),
  requestEmailCode: (email: string) =>
    request<{ expires_at: number }>("POST", "/settings/email/verify-request", { email }),
  confirmEmailCode: (code: string) => request<void>("POST", "/settings/email/verify-confirm", { code }),
  testEmail: () => request<void>("POST", "/settings/email/test"),
  notifications: (params: NotificationQuery, signal?: AbortSignal) =>
    request<Page<NotificationItem>>("GET", `/notifications${query(params)}`, undefined, signal),

  admin: {
    health: (signal?: AbortSignal) => request<AdminHealth>("GET", "/admin/health", undefined, signal),
    retryFailed: () => request<{ retried: number }>("POST", "/admin/notifications/retry-failed"),
    telegram: (signal?: AbortSignal) =>
      request<AdminTelegramSettings>("GET", "/admin/settings/telegram", undefined, signal),
    updateTelegram: (body: UpdateAdminTelegramBody) =>
      request<AdminTelegramSettings>("PUT", "/admin/settings/telegram", body),
    testTelegram: () => request<TelegramTestResult>("POST", "/admin/settings/telegram/test"),
    smtp: (signal?: AbortSignal) => request<AdminSmtpSettings>("GET", "/admin/settings/smtp", undefined, signal),
    updateSmtp: (body: UpdateAdminSmtpBody) => request<AdminSmtpSettings>("PUT", "/admin/settings/smtp", body),
    testSmtp: (to: string) => request<void>("POST", "/admin/settings/smtp/test", { to }),
    general: (signal?: AbortSignal) =>
      request<AdminGeneralSettings>("GET", "/admin/settings/general", undefined, signal),
    updateGeneral: (body: AdminGeneralSettings) =>
      request<AdminGeneralSettings>("PUT", "/admin/settings/general", body),
    users: (signal?: AbortSignal) => request<{ items: AdminUser[] }>("GET", "/admin/users", undefined, signal),
    updateUser: (id: string, body: UpdateAdminUserBody) =>
      request<AdminUser>("PATCH", `/admin/users/${encodeURIComponent(id)}`, body),
  },
};
