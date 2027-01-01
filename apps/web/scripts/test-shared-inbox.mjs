// Run in apps/web against a normal Vite preview, with all API calls mocked.
import assert from "node:assert/strict"
import fs from "node:fs"
import ts from "typescript"

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE || "playwright")
const browser = await chromium.launch(process.env.CHROMIUM_EXECUTABLE ? { executablePath: process.env.CHROMIUM_EXECUTABLE } : {})
const mail = { from: "Netflix <info@account.netflix.com>", subject: "Your Netflix sign-in code" }

async function testRecognition() {
  const page = await browser.newPage()
  const source = ts.transpileModule(fs.readFileSync("src/lib/shared-inbox-code.ts", "utf8"), {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ES2022 },
  }).outputText.replaceAll("export ", "")
  await page.addScriptTag({ content: source })
  const cases = [
    [{ subject: "Netflix：您的登录代码", snippet: "输入此代码登录 输入此代码登录 0382 在您的设备上输入以上代码，以登录 Netflix。此代码将于 15 分钟后失效。" }, "0382"],
    [{ subject: "Netflix：您的登录代码", bodyHtml: "<h1>输入此代码登录</h1><div>0382</div><p>请不要与非同住者分享此代码。</p>" }, "0382"],
    [{ subject: "Netflix：您的登入代碼", bodyText: "輸入此代碼以登入 0382" }, "0382"],
    [{ snippet: "Use 0123 to sign in" }, "0123"],
    [{ subject: "Netflix 登入代碼", bodyHtml: '<style>.logo{width:1000px}</style><span hidden>1234</span><div style="display:none">2345</div><b>003456</b><p>© 2026 Netflix</p>' }, "003456"],
    [{ subject: "Netflix 登录验证码", snippet: "您的验证码是095633。" }, "095633"],
    [{ subject: "Netflix 登录验证码", snippet: "您的验证码是 012345，如非本人请重置密码" }, "012345"],
    [{ subject: "Netflix 登錄驗證碼", bodyText: "請輸入 01234" }, "01234"],
    [{ subject: "Your code to sign in", snippet: "003456" }, "003456"],
    [{ snippet: "Your code is 003456. Enter 003456" }, "003456"],
    ...[
      { from: "info@netflix.com.example.org" }, { from: "Netflix <info@fakenetflix.com>" },
      { subject: "Your Netflix sign-in code 012345-01", snippet: "" },
      { subject: "Netflix 登录验证码", snippet: "如非本人请重置密码，验证码 012345" },
      { subject: "您的 Netflix 临时访问代码", snippet: "输入此代码登录 0382" },
      { subject: "Netflix：您的登录代码", snippet: "输入此代码登录 0382 或 8491" },
      { subject: "Invoice 123456" }, { subject: "Password reset verification code" },
      { subject: "Netflix 登录密码" }, { subject: "Netflix 同戶更新驗證碼" },
      { subject: "Your verification code", snippet: "Invoice 123456" },
      ...["012345 or 123456", "https://example.test/?id=123456", "Sent in 2026", "2026", "0123…",
        "Order code: 123456", "账单验证码 012345", "密码是 123456", "Household code: 123456",
        "1234567", "123456.78", "123456-01", "A123456", "123456@example.test"].map(snippet => ({ snippet })),
    ].map(change => [{ snippet: "012345", ...change }, undefined]),
  ]
  for (const [change, expected] of cases) {
    assert.equal(await page.evaluate(input => netflixLoginCode(input), { ...mail, ...change }), expected, JSON.stringify(change))
  }
  await page.close()
  console.log(cases.length, "recognition cases passed")
}

async function testList(width, theme) {
  const page = await browser.newPage({ viewport: { width, height: 760 }, colorScheme: theme, hasTouch: width < 768 })
  page.setDefaultTimeout(4500)
  const first = { ...mail, id: "first", receivedAt: "2025-02-01T10:00:00Z", snippet: "Read your message", fromName: "Netflix".repeat(12) }
  const responsiveHtml = `<html><head><style>
    .mobile { display:none } @media(max-width:600px) { .mobile { display:block } .desktop { display:none } }
    </style></head><body><div class="mobile">手机模板</div><div class="desktop">桌面模板</div>
    <table style="width:640px;min-width:640px"><tr><td nowrap><div style="width:600px">Sign-in code</div>
    <div>012345</div></td></tr></table><p>https://example.test/${"a".repeat(140)}</p></body></html>`
  const second = { ...first, id: "second", subject: "Netflix：您的登录代码", snippet: "输入此代码登录 输入此代码登录 0123" }
  const invoice = { ...second, id: "invoice", subject: "Invoice 123456" }
  const more = { ...second, id: "more", snippet: "验证码 008899" }
  const ambiguous = { ...first, id: "ambiguous", subject: "Netflix 登入代碼", snippet: "代碼 004321" }
  let revoked = false
  const details = []
  const unexpectedRequests = []
  await page.route("**/api/**", route => {
    const url = new URL(route.request().url())
    if (!url.pathname.startsWith("/api/shared-inbox") || url.href.includes("nis_") ||
        !["Bearer nis_first", "Bearer nis_second"].includes(route.request().headers().authorization)) {
      unexpectedRequests.push(url.pathname)
      return route.abort()
    }
    if (revoked) return route.fulfill({ status: 404, json: {} })
    const switched = route.request().headers().authorization === "Bearer nis_second"
    if (url.pathname.endsWith("/shared-inbox")) {
      const data = switched ? { items: [invoice] } : url.search ? { items: [second, more, ambiguous] } : { items: [first, second, invoice], nextCursor: "3" }
      return route.fulfill({ json: { ...data, mailboxAddress: "shared@example.test", windowMinutes: 60 } })
    }
    const id = url.pathname.split("/").pop()
    details.push(id)
    return route.fulfill({ json: id === "first" ? { ...first, bodyHtml: responsiveHtml } : { second, invoice, more, ambiguous: { ...ambiguous, bodyText: "代碼 004321 或 009876" } }[id] })
  })
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", { value: { writeText: async value => {
      if (window.rejectCopy) throw Error()
      window.copied = value
    } } })
  })
  await page.goto((process.env.BASE_URL || "http://127.0.0.1:5274") + "/shared-inbox#nis_first")
  const button = name => page.getByRole("button", { name })
  const badge = button(/^复制验证码 0123$/)
  await button("复制验证码 012345").waitFor()
  assert.equal(await page.locator("html.dark").count(), Number(theme === "dark"))
  assert.equal(await button(/复制验证码/).count(), 2)
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
  const rowHeight = await button(/Invoice/).evaluate(node => node.parentElement.offsetHeight)
  for (const el of await button(/复制验证码/).all()) {
    assert(await el.evaluate(node => {
      const rect = node.getBoundingClientRect()
      const snippet = node.nextElementSibling.getBoundingClientRect()
      return rect.height === 22 && rect.right < snippet.left && snippet.width > 0 &&
        Math.abs(rect.top + rect.height / 2 - snippet.top - snippet.height / 2) < 1
    }))
    assert.equal(await el.evaluate(node => node.parentElement.parentElement.offsetHeight), rowHeight)
  }
  if (process.env.SCREENSHOT_DIR) await page.screenshot({ path: process.env.SCREENSHOT_DIR + "/" + width + "-" + theme + ".png" })
  const before = await badge.boundingBox()
  assert.equal(await badge.locator("svg.lucide-copy").count(), 1)
  await (width < 768 ? badge.tap() : badge.click())
  const copied = button("已复制")
  await copied.waitFor()
  assert.deepEqual(await copied.boundingBox(), before)
  assert.equal(await copied.locator("svg.lucide-check").count(), 1)
  await page.waitForTimeout(200)
  assert(await copied.evaluate(node => {
    const [r, g, b] = getComputedStyle(node).backgroundColor.match(/\d+/g).map(Number)
    return g > r && g > b
  }))
  if (process.env.SCREENSHOT_DIR) await page.screenshot({ path: process.env.SCREENSHOT_DIR + "/" + width + "-" + theme + "-copied.png" })
  assert.equal(await page.evaluate(() => window.copied), "0123")
  assert.deepEqual(details, ["first"])
  assert.equal(await page.locator("section[aria-label=邮件详情]").isVisible(), width >= 768)
  await page.evaluate(() => { window.rejectCopy = true })
  await button("复制验证码 012345").click()
  await button("复制失败").waitFor()
  await button("已复制").waitFor({ state: "hidden" })
  assert.equal(await badge.locator("svg.lucide-copy").count(), 1)
  await page.evaluate(() => { window.rejectCopy = false })
  await button("加载更多").click()
  await page.getByText("5 封").waitFor()
  await button("复制验证码 008899").click()
  assert.equal(await page.evaluate(() => window.copied), "008899")
  await button("复制验证码 004321").waitFor()
  await button(ambiguous.subject).click()
  await page.getByRole("heading", { name: ambiguous.subject }).waitFor()
  if (width < 768) await button("返回列表").click()
  assert.equal(await button(/004321/).count(), 0)
  const snippet = page.getByText(second.snippet, { exact: true }).first()
  const box = await snippet.boundingBox()
  await page.mouse.click(box.x + 10, box.y + 5)
  await page.getByRole("heading", { name: second.subject }).waitFor()
  if (width < 768) await button("返回列表").click()
  assert.equal(await button(/004321/).count(), 0, "Rejected snippet must stay hidden after selection changes")
  await button(/Your Netflix/).click()
  await page.getByRole("heading", { name: first.subject }).waitFor()
  const frame = page.frameLocator('iframe[title="邮件正文"]')
  await frame.getByText(width < 768 ? "手机模板" : "桌面模板").waitFor()
  assert.equal(await frame.getByText(width < 768 ? "桌面模板" : "手机模板").isVisible(), false)
  assert(await frame.locator("body").evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  if (width < 768) await button("返回列表").click()
  await button("刷新邮件").click()
  await button(/008899/).waitFor({ state: "detached" })
  await button("复制验证码 012345").waitFor()
  await page.evaluate(() => { location.hash = "nis_second" })
  await page.getByText("1 封").waitFor()
  assert.equal(await button(/复制验证码|已复制/).count(), 0)
  revoked = true
  await button("刷新邮件").click()
  await page.getByText("分享链接无效或已失效").waitFor()
  // Exercise revocation while codes are visible, including the detail and pagination paths.
  for (const action of ["加载更多", second.subject]) {
    revoked = false
    await page.goto("about:blank")
    await page.goto((process.env.BASE_URL || "http://127.0.0.1:5274") + "/shared-inbox#nis_first")
    await button("复制验证码 012345").waitFor()
    assert.equal(await page.evaluate(() => location.hash), "")
    revoked = true
    await button(action).click()
    await page.getByText("分享链接无效或已失效").waitFor()
    assert.equal(await page.locator("section[aria-label=邮件列表], section[aria-label=邮件详情]").count(), 0)
  }
  assert.deepEqual(unexpectedRequests, [])
  await page.close()
  console.log(width, theme, rowHeight, "px rows passed")
}

try {
  await testRecognition()
  for (const theme of ["light", "dark"]) {
    await Promise.all([320, 390, 430, 1440].map(width => testList(width, theme)))
  }
} finally { await browser.close() }
