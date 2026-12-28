import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { browser } from "@/lib/auth-redirect";
import { createQueryClient } from "@/lib/query-client";
import { mockApi, renderApp } from "./helpers";

const LOGIN = "https://auth.example.com/login?return_to=https%3A%2F%2Fwatch.example.com";
let go: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  go = vi.spyOn(browser, "go").mockImplementation(() => {});
});
afterEach(() => vi.unstubAllGlobals());

describe("session gate", () => {
  it("redirects a signed-out visitor once, then waits for a click", async () => {
    mockApi({}, () => ({ status: 401, body: { error: "unauthorized", login_url: LOGIN } }));
    const first = renderApp();
    await waitFor(() => expect(go).toHaveBeenCalledWith(LOGIN));
    first.unmount();

    // The portal sent the browser straight back without a session.
    go.mockClear();
    renderApp();
    const button = await screen.findByRole("button", { name: "Giriş yap" });
    await new Promise((resolve) => setTimeout(resolve, 700));
    expect(go).not.toHaveBeenCalled();
    await userEvent.click(button);
    expect(go).toHaveBeenCalledWith(LOGIN);
  });

  it("asks for the second factor with aal=aal2", async () => {
    mockApi({}, () => ({ status: 403, body: { error: "aal2_required", login_url: LOGIN } }));
    renderApp();
    await screen.findByText("İki adımlı doğrulama gerekiyor");
    await waitFor(() => expect(go).toHaveBeenCalledWith(`${LOGIN}&aal=aal2`));
  });

  it("explains a suspended account and does not redirect", async () => {
    mockApi({}, () => ({ status: 403, body: { error: "account_disabled" } }));
    renderApp();
    await screen.findByText("Hesabınız askıya alındı");
    expect(go).not.toHaveBeenCalled();
  });

  it("recovers from an auth outage with the retry button", async () => {
    let down = true;
    mockApi({}, () => (down ? { status: 503, body: { error: "auth_unavailable" } } : undefined));
    renderApp();
    await screen.findByText("Oturum servisine ulaşılamıyor");
    down = false;
    await userEvent.click(screen.getByRole("button", { name: "Tekrar dene" }));
    await screen.findByRole("heading", { name: "Altyapı Sağlık Skoru" });
  });

  it("replaces the page when the session ends during use", async () => {
    let expired = false;
    mockApi({}, () => (expired ? { status: 401, body: { error: "unauthorized", login_url: LOGIN } } : undefined));
    renderApp();
    await screen.findAllByRole("link", { name: "example.org" });
    expired = true;
    await userEvent.click(screen.getAllByRole("button", { name: /Şimdi Kontrol Et/ })[0]!);
    await screen.findByText("Oturum açmanız gerekiyor");
    expect(screen.queryByText("shop.example")).not.toBeInTheDocument();
  });
});

describe("dashboard", () => {
  it("shows a known registrar even if the registry withholds expiry", async () => {
    const { backend } = mockApi();
    const item = backend.domains()[0]!;
    Object.assign(item, { expiry_source: "unpublished", expires_at: null, remaining_days: null, registrar: "Registry Test Ltd" });
    renderApp();
    await screen.findByText("Bitiş tarihi yayımlanmıyor");
    await userEvent.click(screen.getByRole("link", { name: item.name }));
    const sheet = await screen.findByRole("dialog", { name: item.name });
    expect(within(sheet).getByText("Registry Test Ltd")).toBeInTheDocument();
    expect(within(sheet).getByText("Bitiş tarihi yayımlanmıyor")).toBeInTheDocument();
    expect(within(sheet).queryByText(/Son kontrol başarısız/)).not.toBeInTheDocument();
  });

  it("lets the user set and clear manual expiry date and registrar", async () => {
    const { calls, backend } = mockApi();
    const item = backend.domains()[0]!;
    Object.assign(item, { expiry_source: "unpublished", expires_at: null, registrar: "Registry Test Ltd" });
    window.history.replaceState(null, "", `/domains/${item.id}`);
    renderApp();
    const sheet = await screen.findByRole("dialog", { name: item.name });
    await userEvent.click(within(sheet).getByRole("tab", { name: "Kayıt" }));
    await userEvent.type(within(sheet).getByLabelText("Manuel bitiş tarihi"), "2032-02-29");
    await userEvent.type(within(sheet).getByLabelText("Manuel registrar"), "My Manual Registrar");
    await userEvent.click(within(sheet).getByRole("button", { name: "Kaydet" }));
    await within(sheet).findByText("My Manual Registrar");
    expect(within(sheet).getByText("Manuel")).toBeInTheDocument();
    expect(calls.find((call) => call.method === "PATCH")?.body).toEqual({
      manual_expiry: "2032-02-29",
      manual_registrar: "My Manual Registrar",
    });

    const resetButtons = within(sheet).getAllByRole("button", { name: "Otomatiğe dön" });
    for (const button of resetButtons) await userEvent.click(button);
    await userEvent.click(within(sheet).getByRole("button", { name: "Kaydet" }));
    await within(sheet).findByText("Bitiş tarihi yayımlanmıyor");
    expect(within(sheet).getByText("Registry Test Ltd")).toBeInTheDocument();
    expect(calls.filter((call) => call.method === "PATCH").at(-1)?.body).toEqual({
      manual_expiry: null,
      manual_registrar: null,
    });
  });

  it("explains unavailable private suffix expiry in the list and details", async () => {
    const { backend } = mockApi();
    const item = backend.domains()[0]!;
    Object.assign(item, { expiry_source: "psl", expires_at: null, remaining_days: null, registrar: "" });
    renderApp();
    await screen.findByText("Bitiş tarihi izlenemiyor");
    await userEvent.click(screen.getByRole("link", { name: item.name }));
    const sheet = await screen.findByRole("dialog", { name: item.name });
    expect(within(sheet).getByText("Bitiş tarihi izlenemiyor")).toBeInTheDocument();
    expect(within(sheet).queryByText("Bilinmiyor")).not.toBeInTheDocument();
    expect(within(sheet).getByText(item.ssl_targets[0]!.host + ":443")).toBeInTheDocument();
  });

  it("hides admin navigation from regular users", async () => {
    mockApi({ admin: false });
    window.history.replaceState(null, "", "/admin");
    renderApp();
    await screen.findByText("Bu sayfaya erişiminiz yok");
    expect(screen.queryByRole("link", { name: "Yönetim" })).not.toBeInTheDocument();
  });

  it("switches language, remembers it and stores it on the profile", async () => {
    const { calls } = mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("button", { name: /English/ }));
    await screen.findByRole("heading", { name: "Infrastructure Health Score" });
    expect(localStorage.getItem("gdw.locale")).toBe("en");
    expect(document.documentElement.lang).toBe("en");
    await waitFor(() =>
      expect(calls.find((call) => call.path === "/me/preferences")).toMatchObject({
        method: "PATCH",
        csrf: "demo-csrf-token",
        body: { locale: "en", timezone: "UTC" },
      }),
    );
  });

  it("opens a domain from the timeline with the keyboard and removes its last target", async () => {
    const { backend } = mockApi();
    backend.domains()[0]!.ssl_targets.splice(1);
    renderApp();
    const mark = await screen.findByRole("button", { name: /^example\.org, Domain · 2 gün/ });
    mark.focus();
    await userEvent.keyboard("{Enter}");
    const sheet = await screen.findByRole("dialog", { name: "example.org" });
    expect(window.location.pathname).toMatch(/^\/domains\/\d+$/);
    await userEvent.click(await within(sheet).findByRole("button", { name: /example\.org:443 hedefini kaldır/ }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Kaldır" }));
    await screen.findByText(/Bu domain için SSL izlenmiyor/);
    expect(backend.domains()[0]!.ssl_targets).toEqual([]);
  });

  it("opens a domain from the timeline with the mouse", async () => {
    mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("button", { name: /^example\.org, Domain · 2 gün/ }));
    await screen.findByRole("dialog", { name: "example.org" });
  });

  it("never saves an incomplete manual date as empty", async () => {
    const { calls, backend } = mockApi();
    const item = backend.domains()[0]!;
    item.manual_expiry = "2032-02-29";
    window.history.replaceState(null, "", `/domains/${item.id}`);
    renderApp();
    const sheet = await screen.findByRole("dialog", { name: item.name });
    await userEvent.click(within(sheet).getByRole("tab", { name: "Kayıt" }));
    const input = within(sheet).getByLabelText("Manuel bitiş tarihi");
    // Browsers report a half-typed date as an empty value with badInput.
    Object.defineProperty(input, "validity", { configurable: true, value: { badInput: true } });
    fireEvent.change(input, { target: { value: "" } });
    expect(within(sheet).getByRole("alert")).toHaveTextContent("Geçerli ve eksiksiz bir tarih girin");
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(within(sheet).getByRole("button", { name: "Kaydet" })).toBeDisabled();
    await userEvent.click(within(sheet).getByRole("button", { name: "Geri al" }));
    expect(within(sheet).queryByRole("alert")).not.toBeInTheDocument();
    expect(within(sheet).getByLabelText("Manuel bitiş tarihi")).toHaveValue("2032-02-29");

    // Starting from an empty field the value never changes, only blur tells.
    await userEvent.click(within(sheet).getByRole("button", { name: "Otomatiğe dön" }));
    const empty = within(sheet).getByLabelText("Manuel bitiş tarihi");
    Object.defineProperty(empty, "validity", { configurable: true, value: { badInput: true } });
    fireEvent.blur(empty);
    expect(within(sheet).getByRole("button", { name: "Kaydet" })).toBeDisabled();
    expect(calls.some((call) => call.method === "PATCH")).toBe(false);
  });

  it("judges the registration by its own check and keeps the note for old dates only", async () => {
    const { backend } = mockApi();
    const [first, second] = backend.domains();
    Object.assign(first!, { expires_at: null, expiry_source: "", last_error: "timeout" });
    first!.ssl_targets[0]!.last_checked_at = null;
    Object.assign(second!, { manual_expiry: "2032-02-29", last_error: "timeout" });
    window.history.replaceState(null, "", `/domains/${first!.id}`);
    const view = renderApp();
    let sheet = await screen.findByRole("dialog", { name: first!.name });
    expect(within(sheet).queryByText("İlk kontrol sırada")).not.toBeInTheDocument();
    view.unmount();
    window.history.replaceState(null, "", `/domains/${second!.id}`);
    renderApp();
    sheet = await screen.findByRole("dialog", { name: second!.name });
    expect(within(sheet).getByText(/Son kontrol başarısız/)).toBeInTheDocument();
    expect(within(sheet).queryByText(/son başarılı kontrolden/)).not.toBeInTheDocument();
  });

  it("keeps an open detail fresh until the first check is done", async () => {
    const { backend } = mockApi();
    const item = backend.domains()[0]!;
    Object.assign(item, { created_at: Math.floor(Date.now() / 1000), last_checked_at: null, expires_at: null, registrar: "" });
    window.history.replaceState(null, "", `/domains/${item.id}`);
    renderApp();
    const sheet = await screen.findByRole("dialog", { name: item.name });
    await within(sheet).findByText("Henüz yok");
    // Let the first detail response arrive, so only polling can bring the change.
    await new Promise((resolve) => setTimeout(resolve, 200));
    Object.assign(item, { last_checked_at: 5, registrar: "Fresh Registrar" });
    await within(sheet).findByText("Fresh Registrar", {}, { timeout: 5000 });
  }, 10_000);

  it("reloads an open detail once the list knows a newer check", async () => {
    const { backend, calls } = mockApi();
    const item = backend.domains()[0]!;
    const client = createQueryClient();
    window.history.replaceState(null, "", `/domains/${item.id}`);
    renderApp(client);
    const sheet = await screen.findByRole("dialog", { name: item.name });
    const loads = () => calls.filter((call) => call.path === `/domains/${item.id}`).length;
    await waitFor(() => expect(loads()).toBe(1));
    // The detail is up to date, so a list refresh alone must not reload it.
    await client.invalidateQueries({ queryKey: ["domains"] });
    expect(loads()).toBe(1);
    // A slow check ended after the button had stopped waiting for it.
    const target = item.ssl_targets[0]!;
    Object.assign(item, { registrar: "Late Registrar" });
    target.last_checked_at = (target.last_checked_at ?? 0) + 1000;
    await client.invalidateQueries({ queryKey: ["domains"] });
    await within(sheet).findByText("Late Registrar");
    expect(loads()).toBe(2);
  });

  it("adds domains in bulk and shows a result per line", async () => {
    const { calls } = mockApi({ empty: true });
    renderApp();
    await screen.findByText("Henüz domain eklemediniz");
    await userEvent.click(screen.getAllByRole("button", { name: "Domain Ekle" })[0]!);
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("radio", { name: "Toplu" }));
    await userEvent.click(within(dialog).getByRole("textbox", { name: /Domain listesi/ }));
    await userEvent.paste("one.example\nwww.one.example\nbad_name");
    await userEvent.click(within(dialog).getByRole("button", { name: "İzlemeyi Başlat" }));
    await within(dialog).findByText("1 eklendi, 1 atlandı, 1 hatalı");
    expect(calls.find((call) => call.path === "/domains/bulk")?.body).toEqual({
      inputs: ["one.example", "www.one.example", "bad_name"],
      monitor_ssl: true,
      ssl_port: 443,
    });
  });

  it("sends null to go back to the inherited alert days", async () => {
    const { calls, backend } = mockApi();
    const domain = backend.domains()[1]!;
    window.history.replaceState(null, "", `/domains/${domain.id}`);
    renderApp();
    await userEvent.click(await screen.findByRole("tab", { name: "Uyarı Günleri" }));
    await userEvent.click(await screen.findByRole("switch", { name: "Domain için profil varsayılanını kullan" }));
    await userEvent.click(screen.getByRole("button", { name: "Kaydet" }));
    await waitFor(() => expect(domain.custom_domain_days).toBeNull());
    expect(calls.find((call) => call.method === "PATCH")?.body).toEqual({ custom_domain_days: null });
  });

  it("renders domain facts and SSL targets immediately from cache while detail logs stream", async () => {
    let releaseDetail!: () => void;
    const detailGate = new Promise<void>((resolve) => {
      releaseDetail = resolve;
    });
    const { backend } = mockApi();
    const first = backend.domains()[0]!;
    const baseFetch = globalThis.fetch;
    vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
      if (url === `/api/v1/domains/${first.id}` && (!init?.method || init.method === "GET")) {
        await detailGate;
      }
      return baseFetch(url, init);
    });

    renderApp();
    const link = (await screen.findAllByRole("link", { name: first.name }))[0]!;
    await userEvent.click(link);

    // Facts and SSL targets appear immediately from keys.domains placeholderData.
    const sheet = await screen.findByRole("dialog", { name: first.name });
    expect(within(sheet).getByText(first.registrar)).toBeInTheDocument();
    expect(within(sheet).getByText(`${first.ssl_targets[0]!.host}:${first.ssl_targets[0]!.port}`)).toBeInTheDocument();

    // History tab indicates loading while detail request is still in flight.
    await userEvent.click(within(sheet).getByRole("tab", { name: /Geçmiş/ }));
    expect(within(sheet).getByRole("status")).toBeInTheDocument();

    releaseDetail();
    await waitFor(() => expect(within(sheet).queryByRole("status")).not.toBeInTheDocument());
  });

  it("prefetches notifications query when hovering the navigation link", async () => {
    const { calls } = mockApi();
    renderApp();
    const navLink = await screen.findByRole("link", { name: "Bildirimler" });
    expect(calls.some((call) => call.path.startsWith("/notifications"))).toBe(false);
    await userEvent.hover(navLink);
    await waitFor(() => expect(calls.some((call) => call.path === "/notifications?page=1&page_size=15")).toBe(true));
  });
});

describe("notifications", () => {
  beforeEach(() => window.history.replaceState(null, "", "/notifications"));

  it("pairs Telegram with a local QR code and switches alerts on", async () => {
    const { calls, backend } = mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("button", { name: "Telegram Bağla" }));
    expect((await screen.findByRole("img", { name: "Telegram bağlantısının QR kodu" })).tagName).toBe("svg");
    expect(screen.getByRole("link", { name: "Telegram'da aç" })).toHaveAttribute("href", expect.stringMatching(/^https:\/\/t\.me\//));
    Object.assign(backend.settings, { telegram_linked: true, telegram_linked_at: 5, telegram_username: "demo_operator" });
    await screen.findByText("@demo_operator", {}, { timeout: 5000 });
    await waitFor(() => expect(calls.some((call) => (call.body as { telegram_enabled?: boolean })?.telegram_enabled)).toBe(true));
  }, 10_000);

  it("reloads domains and reminders after a timezone change", async () => {
    const { calls } = mockApi();
    renderApp();
    const zone = await screen.findByLabelText("Saat dilimi");
    await waitFor(() => expect(calls.some((call) => call.path.startsWith("/domains"))).toBe(true));
    const seen = calls.length;
    await userEvent.selectOptions(zone, "Asia/Tokyo");
    await waitFor(() => {
      const later = calls.slice(seen).map((call) => call.path);
      expect(later.some((path) => path.startsWith("/domains"))).toBe(true);
      expect(later.some((path) => path.startsWith("/notifications"))).toBe(true);
    });
  });

  it("verifies a custom address with a pasted code", async () => {
    const { backend } = mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("radio", { name: "Özel Adres" }));
    await userEvent.type(screen.getByRole("textbox", { name: "E-posta adresi" }), "alerts@example.net");
    await userEvent.click(screen.getByRole("button", { name: "Kod Gönder" }));
    const first = await screen.findByRole("textbox", { name: "Kodun 1. hanesi" });
    await userEvent.click(first);
    await userEvent.paste("111111");
    await screen.findByText("Kod hatalı veya süresi dolmuş.");
    await userEvent.click(first);
    await userEvent.keyboard("482910");
    await screen.findByText("alerts@example.net");
    expect(backend.settings.email_mode).toBe("custom");
  });

  it("needs two confirmations and the word DELETE to erase data", async () => {
    const { calls } = mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("button", { name: "Verilerimi sil" }));
    await userEvent.click(await screen.findByRole("button", { name: "Devam et" }));
    const confirm = screen.getByRole("button", { name: "Kalıcı olarak sil" });
    await userEvent.type(screen.getByRole("textbox", { name: /DELETE/ }), "delete");
    expect(confirm).toBeDisabled();
    await userEvent.clear(screen.getByRole("textbox", { name: /DELETE/ }));
    await userEvent.type(screen.getByRole("textbox", { name: /DELETE/ }), "DELETE");
    await userEvent.click(confirm);
    await screen.findByText("Henüz domain eklemediniz");
    expect(calls.find((call) => call.path === "/me/data")?.body).toEqual({ confirm: "DELETE" });
  });
});

describe("admin", () => {
  beforeEach(() => window.history.replaceState(null, "", "/admin"));

  it("shows only the masked token and keeps it when saving", async () => {
    const { calls } = mockApi();
    renderApp();
    await screen.findByText("123456:***abcd");
    expect(screen.getByLabelText("Yeni token")).toHaveValue("");
    await userEvent.click(screen.getByRole("switch", { name: "Bot etkin" }));
    await userEvent.click(screen.getByRole("button", { name: "Kaydet" }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === "PUT")?.body).toEqual({ enabled: false }),
    );
  });

  it("omits an untouched SMTP password and follows the TLS mode's port", async () => {
    const { calls } = mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("tab", { name: "E-posta (SMTP)" }));
    await userEvent.selectOptions(await screen.findByLabelText("Şifreleme"), "starttls");
    expect(screen.getByLabelText("Port")).toHaveValue("587");
    await userEvent.click(screen.getByRole("button", { name: "Kaydet" }));
    await waitFor(() => expect(calls.some((call) => call.method === "PUT")).toBe(true));
    const body = calls.find((call) => call.method === "PUT")!.body;
    expect(body).toMatchObject({ port: 587, tls_mode: "starttls" });
    expect(body).not.toHaveProperty("password");
  });

  it("locks the admin's own switch and confirms before suspending others", async () => {
    const { calls } = mockApi();
    renderApp();
    await userEvent.click(await screen.findByRole("tab", { name: "Kullanıcılar & Kotalar" }));
    expect(await screen.findByRole("switch", { name: "ops@example.com erişimi" })).toBeDisabled();
    await userEvent.click(screen.getByRole("switch", { name: "sec@example.org erişimi" }));
    expect(calls.some((call) => call.method === "PATCH")).toBe(false);
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Askıya al" }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === "PATCH")).toMatchObject({
        path: "/admin/users/demo-user-2",
        body: { disabled: true },
      }),
    );
  });
});
