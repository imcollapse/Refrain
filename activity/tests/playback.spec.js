const { test, expect } = require("@playwright/test");

test("two listeners share the timeline but keep their own volume", async ({ page, browser }) => {
  const second = await browser.newPage({viewport: {width: 390, height: 810}});
  const seconds = p => p.locator("audio").evaluate(a => a.currentTime);
  const sound = async p => {
    await expect.poll(async () => await p.locator("#listen").isVisible() || await seconds(p) > .1).toBeTruthy();
    if (await p.locator("#listen").isVisible()) await p.locator("#listen").click();
    await expect.poll(() => seconds(p)).toBeGreaterThan(.3);
  };
  await page.goto("/");
  await page.getByRole("button", {name: "Add 440"}).click();
  await sound(page);
  await page.getByRole("button", {name: "Add 880"}).click();
  await page.locator("#seek").fill("7000");
  await expect.poll(() => seconds(page)).toBeGreaterThan(6);
  await second.goto("/");
  await sound(second);
  await expect.poll(async () => Math.abs(await seconds(page) - await seconds(second))).toBeLessThan(.5);
  await second.locator("#volume").fill("22");
  await expect(second.locator("audio")).toHaveJSProperty("volume", .22);
  await expect(page.locator("audio")).toHaveJSProperty("volume", .75);
  await page.locator("#toggle").click();
  await expect(second.locator("audio")).toHaveJSProperty("paused", true);
  await second.locator("#toggle").click();
  await expect(page.locator("audio")).toHaveJSProperty("paused", false);
  await second.locator("#skip").click();
  await expect(page.locator("h1")).toHaveText("880");
  await sound(page);
  await page.locator("#seek").fill("23300");
  await expect(second.locator("h1")).toHaveText("Pick the first song");
  await second.close();
});

test("embedded SDK handshake selects the Discord instance", async ({page}) => {
  // Simulate only the parent window and app ID. Go tests cover signed requests.
  await page.route("**/config", route => route.fulfill({json: {local:false, appId:"123"}}));
  await page.addInitScript(() => {
    window.addEventListener("message", ({data}) => {
      if (data?.[0] !== 0 || data[1]?.client_id !== "123") return;
      window.postMessage([1, {
        cmd: "DISPATCH", evt: "READY", nonce: null,
        data: {v: 1, config: {api_endpoint: "localhost", environment: "test"}}
      }], location.origin);
    });
  });
  const joined = page.waitForResponse("**/api/room/i-123-gc-456");
  await page.goto("/?frame_id=x&instance_id=i-123-gc-456&platform=desktop");
  await joined;
  await page.getByRole("button", {name: "Add 440"}).click();
  await expect.poll(() => page.locator("audio").evaluate(a => a.currentTime)).toBeGreaterThan(.1);
  await expect(page.locator("#session")).toHaveText("Shared listening");
});
