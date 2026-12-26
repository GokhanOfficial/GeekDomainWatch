import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, api, fetchMe, onAuthError } from "@/lib/api";
import { json } from "./helpers";

const ME = { kratos_id: "u1", csrf_token: "token-1" };
const requests: Array<{ url: string; init: RequestInit }> = [];

function replies(...queue: Response[]) {
  requests.length = 0;
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    requests.push({ url, init });
    const next = queue.shift();
    if (!next) throw new TypeError("offline");
    return next;
  });
}

const csrf = (index: number) => new Headers(requests[index]!.init.headers).get("X-CSRF-Token");
const failure = (promise: Promise<unknown>) => promise.then(() => expect.unreachable(), (error: ApiError) => error);

afterEach(() => vi.unstubAllGlobals());

describe("CSRF", () => {
  it("sends the /me token on mutations and not on reads", async () => {
    replies(json({ status: 200, body: ME }), json({ status: 200, body: {} }), json({ status: 204 }));
    await fetchMe();
    await api.notificationSettings();
    await api.deleteDomain(7);
    expect([csrf(0), csrf(1), csrf(2)]).toEqual([null, null, "token-1"]);
    expect(requests[2]).toMatchObject({ url: "/api/v1/domains/7", init: { method: "DELETE", credentials: "same-origin" } });
  });

  it("never sets a same-origin mode, which would send Origin: null", async () => {
    replies(json({ status: 200, body: ME }), json({ status: 204 }));
    await fetchMe();
    await api.testEmail();
    expect(requests.every(({ init }) => init.mode === undefined)).toBe(true);
  });

  it("refreshes a rotated token and retries once", async () => {
    const invalid = { status: 403, body: { error: "csrf_invalid" } };
    replies(
      json({ status: 200, body: ME }),
      json(invalid),
      json({ status: 200, body: { ...ME, csrf_token: "token-2" } }),
      json({ status: 204 }),
    );
    await fetchMe();
    await api.deleteDomain(1);
    expect(csrf(3)).toBe("token-2");

    replies(json(invalid), json({ status: 200, body: ME }), json(invalid));
    expect((await failure(api.deleteDomain(1))).code).toBe("csrf_invalid");
    expect(requests).toHaveLength(3);
  });

  it("does not replay a change as another user", async () => {
    const listener = vi.fn();
    onAuthError(listener);
    replies(
      json({ status: 200, body: ME }),
      json({ status: 403, body: { error: "csrf_invalid" } }),
      json({ status: 200, body: { kratos_id: "u2", csrf_token: "token-9" } }),
    );
    await fetchMe();
    await failure(api.deleteDomain(1));
    expect(requests).toHaveLength(3);
    expect(listener.mock.calls[0]![0].code).toBe("session_changed");
  });
});

describe("errors", () => {
  it.each([
    [401, "unauthorized", true],
    [403, "aal2_required", true],
    [403, "account_disabled", true],
    [403, "forbidden", false],
    [503, "auth_unavailable", false],
  ])("%i %s ends the session: %s", async (status, error, ends) => {
    const listener = vi.fn();
    onAuthError(listener);
    replies(json({ status, body: { error, login_url: "https://auth.example.com/login" } }));
    expect(await failure(api.notificationSettings())).toMatchObject({ status, code: error });
    expect(listener).toHaveBeenCalledTimes(ends ? 1 : 0);
  });

  it("reads the cooldown from details, the body or the header", async () => {
    replies(
      json({ status: 429, body: { error: "rate_limited", details: { retry_after_secs: 41 } } }),
      json({ status: 429, body: { error: "rate_limited", retry_after_secs: 12 } }),
      json({ status: 429, body: { error: "rate_limited" } }, { "Retry-After": "9" }),
    );
    const seconds = [];
    for (let i = 0; i < 3; i += 1) seconds.push((await failure(api.checkDomain(1))).retryAfter);
    expect(seconds).toEqual([41, 12, 9]);
  });

  it("reports offline and non-JSON answers as errors", async () => {
    replies(new Response("<html>proxy</html>", { status: 200 }));
    expect((await failure(api.notificationSettings())).code).toBe("bad_response");
    expect((await failure(api.notificationSettings())).code).toBe("network");
  });
});

it("loads every page of domains", async () => {
  const page = (items: number[]) => json({ status: 200, body: { items: items.map((id) => ({ id })), total: 3 } });
  replies(page([1, 2]), page([3]));
  expect((await api.allDomains()).map((domain) => domain.id)).toEqual([1, 2, 3]);
  expect(requests[1]!.url).toContain("page=2");
});
