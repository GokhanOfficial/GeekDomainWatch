/**
 * Wire types for `/api/v1`. The prose version lives in docs/FRONTEND_API_CONTRACT.md.
 * Every timestamp is an integer in Unix seconds.
 */
export type Locale = "tr" | "en";
export type CheckKind = "domain" | "ssl";
export type Channel = "telegram" | "email";

export type CheckErrorCode =
  | "not_found"
  | "no_expiry"
  | "rate_limited"
  | "timeout"
  | "network"
  | "parse"
  | "tls"
  | "blocked"
  | "other";

export interface ApiErrorBody {
  error: string;
  message?: string;
  login_url?: string;
  details?: Record<string, unknown>;
}

export interface Me {
  kratos_id: string;
  kratos_email: string;
  kratos_email_verified: boolean;
  display_name: string;
  timezone: string;
  locale: Locale;
  is_admin: boolean;
  csrf_token: string;
  auth_urls: { login_url: string; settings_url: string };
  domain_count: number;
  domain_limit: number;
  /** Maximum SSL targets per domain. */
  target_limit: number;
  telegram_bot_configured: boolean;
  telegram_bot_username: string;
  smtp_configured: boolean;
}

export interface Preferences {
  timezone: string;
  locale: Locale;
}

export interface SslTarget {
  id: number;
  host: string;
  port: number;
  expires_at: number | null;
  remaining_days: number | null;
  issuer: string;
  cert_covers_host: boolean | null;
  chain_trusted: boolean | null;
  last_checked_at: number | null;
  fail_count: number;
  last_error: CheckErrorCode | "";
}

export interface Domain {
  id: number;
  name: string;
  registrar: string;
  manual_expiry: string | null;
  manual_registrar: string | null;
  expires_at: number | null;
  remaining_days: number | null;
  expiry_source: "rdap" | "whois" | "psl" | "unpublished" | "manual" | "";
  last_checked_at: number | null;
  next_check_at: number;
  fail_count: number;
  last_error: CheckErrorCode | "";
  notify_paused: boolean;
  custom_domain_days: number[] | null;
  custom_ssl_days: number[] | null;
  effective_domain_days: number[];
  effective_ssl_days: number[];
  notes: string;
  created_at: number;
  ssl_targets: SslTarget[];
}

export interface CheckLog {
  id: number;
  target_id: number | null;
  kind: CheckKind;
  status: "ok" | "error";
  source: "rdap" | "whois" | "psl" | "unpublished" | "tls" | "";
  expires_at: number | null;
  error_code: CheckErrorCode | "";
  duration_ms: number;
  checked_at: number;
}

export type NotificationStatus = "pending" | "sent" | "skipped" | "failed";

export interface NotificationItem {
  id: number;
  domain_id: number;
  domain_name: string;
  target_id: number | null;
  target_host: string | null;
  target_port: number | null;
  kind: CheckKind;
  channel: Channel;
  threshold_days: number;
  expires_at: number;
  status: NotificationStatus;
  attempts: number;
  last_error: string;
  created_at: number;
  sent_at: number | null;
}

export interface DomainDetail extends Domain {
  check_logs: CheckLog[];
  notifications: NotificationItem[];
}

export interface Page<T> {
  items: T[];
  page: number;
  page_size: number;
  total: number;
}

export interface DomainSummary {
  total_domains: number;
  expiring_soon: number;
  expired: number;
  ssl_issues: number;
  errors: number;
}

export interface DomainPage extends Page<Domain> {
  summary: DomainSummary;
}

export interface DomainQuery {
  q?: string;
  status?: "all" | "expiring" | "expired" | "error" | "paused";
  sort?: "expiry" | "name" | "created";
  page?: number;
  page_size?: number;
}

export interface CreateDomainBody {
  input: string;
  monitor_ssl: boolean;
  ssl_port: number;
  notes: string;
}

export interface BulkCreateBody {
  inputs: string[];
  monitor_ssl: boolean;
  ssl_port: number;
}

export interface BulkResult {
  input: string;
  status: "added" | "skipped" | "error";
  domain_id?: number;
  name?: string;
  /** Error code for `skipped` and `error` rows, such as `duplicate`. */
  error?: string;
}

export interface UpdateDomainBody {
  manual_expiry?: string | null;
  manual_registrar?: string | null;
  notify_paused?: boolean;
  custom_domain_days?: number[] | null;
  custom_ssl_days?: number[] | null;
  notes?: string;
}

export type EmailMode = "kratos" | "custom";

export interface NotificationSettings {
  telegram_enabled: boolean;
  telegram_linked: boolean;
  telegram_username: string;
  telegram_linked_at: number | null;
  telegram_blocked: boolean;
  telegram_bot_configured: boolean;
  telegram_bot_username: string;
  email_enabled: boolean;
  email_mode: EmailMode;
  kratos_email: string;
  kratos_email_verified: boolean;
  custom_email: string;
  custom_email_verified: boolean;
  smtp_configured: boolean;
  default_domain_days: number[];
  default_ssl_days: number[];
}

export type UpdateNotificationSettingsBody = Partial<
  Pick<
    NotificationSettings,
    "telegram_enabled" | "email_enabled" | "email_mode" | "default_domain_days" | "default_ssl_days"
  >
>;

export interface TelegramLink {
  deep_link: string;
  command: string;
  bot_username: string;
  expires_at: number;
}

export interface NotificationQuery {
  channel?: Channel;
  status?: NotificationStatus;
  domain_id?: number;
  page?: number;
  page_size?: number;
}

export type BotStatus = "running" | "stopped" | "error" | "unconfigured";

export interface AdminTelegramSettings {
  enabled: boolean;
  has_token: boolean;
  token_masked: string;
  bot_username: string;
  bot_id: string;
  status: BotStatus;
  last_error: string;
  last_heartbeat: number | null;
}

export interface UpdateAdminTelegramBody {
  enabled: boolean;
  bot_token?: string;
  clear_token?: boolean;
}

export interface TelegramTestResult {
  status: BotStatus;
  bot_username: string;
  bot_id: string;
}

export type TlsMode = "smtps" | "starttls" | "none";

export interface AdminSmtpSettings {
  enabled: boolean;
  host: string;
  port: number;
  tls_mode: TlsMode;
  username: string;
  has_password: boolean;
  from_address: string;
  from_name: string;
}

export interface UpdateAdminSmtpBody extends Omit<AdminSmtpSettings, "has_password"> {
  /** Omitted or empty keeps the stored password. */
  password?: string;
}

export interface AdminGeneralSettings {
  default_domain_limit: number;
  default_target_limit: number;
  check_interval_hours: number;
  fail_retry_hours: number;
}

export interface AdminUser {
  kratos_id: string;
  kratos_email: string;
  display_name: string;
  domain_count: number;
  ssl_target_count: number;
  telegram_linked: boolean;
  telegram_enabled: boolean;
  email_enabled: boolean;
  domain_limit_override: number | null;
  target_limit_override: number | null;
  disabled_at: number | null;
  created_at: number;
  last_seen_at: number;
}

export interface UpdateAdminUserBody {
  disabled?: boolean;
  domain_limit_override?: number | null;
  target_limit_override?: number | null;
}

export interface AdminHealth {
  total_users: number;
  active_users: number;
  total_domains: number;
  total_ssl_targets: number;
  notifications_pending: number;
  notifications_sent: number;
  notifications_failed: number;
  /** Null until the first heartbeat. */
  worker_heartbeat_age_secs: number | null;
  bot_heartbeat_age_secs: number | null;
  bot_status: BotStatus;
  /** Mirrors HEALTH_MAX_AGE_SECS. */
  health_max_age_secs: number;
}
