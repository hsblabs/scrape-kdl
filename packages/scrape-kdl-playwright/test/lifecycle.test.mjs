import assert from "node:assert/strict";
import test from "node:test";
import { PlaywrightAdapter } from "../dist/index.js";

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeFakePage(gotoBehavior = async () => {}) {
  return {
    on() {},
    goto: gotoBehavior,
    locator: () => ({ all: async () => [] }),
  };
}

test("waitForNetworkIdle returns immediately when closed during the quiet window", async () => {
  const page = makeFakePage();
  const browser = {
    async newContext() {
      return {
        setDefaultTimeout() {},
        setDefaultNavigationTimeout() {},
        async newPage() {
          return page;
        },
        async close() {},
      };
    },
  };
  const adapter = new PlaywrightAdapter(browser);
  await adapter.navigate("http://example.invalid/", { timeoutMs: 5_000 });

  let settled = false;
  const waiting = adapter.waitForNetworkIdle(4_000, { timeoutMs: 500 }).then(() => {
    settled = true;
  });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(settled, false);

  await adapter.close();
  await waiting;
  assert.equal(settled, true);
});

test("waitForNetworkIdle returns immediately when invalidated during the quiet window", async () => {
  const page = makeFakePage();
  const browser = {
    async newContext() {
      return {
        setDefaultTimeout() {},
        setDefaultNavigationTimeout() {},
        async newPage() {
          return page;
        },
        async close() {},
      };
    },
  };
  const adapter = new PlaywrightAdapter(browser);
  await adapter.navigate("http://example.invalid/", { timeoutMs: 5_000 });

  let settled = false;
  const waiting = adapter.waitForNetworkIdle(4_000, { timeoutMs: 500 }).then(() => {
    settled = true;
  });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(settled, false);

  const followUp = adapter.navigate("http://example.invalid/next", { timeoutMs: 5_000 });
  await waiting;
  assert.equal(settled, true);
  await followUp;
  await adapter.close();
});

test("navigate does not attach a page or call goto when newPage resolves during close", async () => {
  const newPageDeferred = deferred();
  const closeDeferred = deferred();
  let gotoCalls = 0;

  const fakePage = makeFakePage(async () => {
    gotoCalls += 1;
  });
  const browser = {
    async newContext() {
      return {
        setDefaultTimeout() {},
        setDefaultNavigationTimeout() {},
        newPage: () => newPageDeferred.promise,
        close: () => closeDeferred.promise,
      };
    },
  };
  const adapter = new PlaywrightAdapter(browser);
  const nav = adapter.navigate("http://example.invalid/", { timeoutMs: 5_000 });
  await new Promise((resolve) => setImmediate(resolve));

  const closing = adapter.close();
  await Promise.resolve();

  newPageDeferred.resolve(fakePage);
  await new Promise((resolve) => setImmediate(resolve));
  closeDeferred.resolve();

  await closing;
  await assert.rejects(nav, /navigation context was invalidated/u);
  assert.equal(gotoCalls, 0);
});

test("navigate does not open a page when addCookies resolves after invalidation", async () => {
  const cookiesDeferred = deferred();
  const closeDeferred = deferred();
  let newPageCalls = 0;

  const browser = {
    async newContext() {
      return {
        setDefaultTimeout() {},
        setDefaultNavigationTimeout() {},
        addCookies: () => cookiesDeferred.promise,
        async newPage() {
          newPageCalls += 1;
          return makeFakePage();
        },
        close: () => closeDeferred.promise,
      };
    },
  };
  const adapter = new PlaywrightAdapter(browser);
  const nav = adapter.navigate("http://example.invalid/", {
    timeoutMs: 5_000,
    session: { cookies: [{ name: "sid", value: "v" }] },
  });
  await new Promise((resolve) => setImmediate(resolve));

  const closing = adapter.close();
  await Promise.resolve();

  cookiesDeferred.resolve();
  await new Promise((resolve) => setImmediate(resolve));
  closeDeferred.resolve();

  await closing;
  await assert.rejects(nav, /navigation context was invalidated/u);
  assert.equal(newPageCalls, 0);
});

test("navigate closes an orphaned context if newContext resolves after abort", async () => {
  const newContextDeferred = deferred();
  let contextClosed = 0;

  const browser = {
    newContext: () => newContextDeferred.promise,
  };
  const adapter = new PlaywrightAdapter(browser);
  const controller = new AbortController();
  const nav = adapter.navigate("http://example.invalid/", {
    timeoutMs: 5_000,
    signal: controller.signal,
  });
  await Promise.resolve();

  controller.abort(new Error("canceled"));
  await assert.rejects(nav, /canceled/u);

  newContextDeferred.resolve({
    setDefaultTimeout() {},
    setDefaultNavigationTimeout() {},
    async close() {
      contextClosed += 1;
    },
  });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(contextClosed, 1);
});
