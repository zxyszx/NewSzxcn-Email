type Mail = { from: string; subject: string; snippet?: string; bodyText?: string; bodyHtml?: string }

function htmlText(html: string) {
  // Keep untrusted markup in an inert template. Never attach it to the page.
  const template = document.createElement("template")
  template.innerHTML = html
  const content = template.content
  content.querySelectorAll("script,style,noscript,head,title,template,[hidden],[aria-hidden=true]").forEach(node => node.remove())
  content.querySelectorAll<HTMLElement>("[style]").forEach(node => {
    if (node.style.display === "none" || node.style.visibility === "hidden") node.remove()
  })
  content.querySelectorAll("br,div,p,td,tr,h1,h2,li").forEach(node => {
    node.before(" ")
    node.after(" ")
  })
  return content.textContent?.trim()
}

const loginSubject = /\b(?:(?:sign|log) ?in code|code to (?:sign|log) in|verification code)\b|(?:登录|登入|登錄)(?:验证|驗證|代)?[码碼]|验证码|驗證碼/i
const unrelated = /\b(?:passwords?|reset|household|invoice|billing|order|receipt|payment|postal|zip)\b|密码|密碼|重[置設设]|忘记|忘記|同[户戶]|家庭|[订訂][单單]|[账帳賬][单單]|发票|發票|付款/i

// Sender matching narrows the template family. It does not authenticate the message.
export function netflixLoginCode(mail: Mail): string | undefined {
  const from = mail.from.trim()
  const sender = from.match(/^[^<>@]*<([^<>]+)>$/)?.[1] ?? from
  if (!/^[\w.+%-]+@(?:[a-z0-9-]+\.)*netflix\.com$/i.test(sender)) return
  const subject = mail.subject.replace(/(sign|log)[-‑–]in\b/gi, "$1 in").replace(/\s+/g, " ").trim()
  if (!loginSubject.test(subject) || unrelated.test(subject)) return

  const text = mail.bodyText?.trim() || (mail.bodyHtml ? htmlText(mail.bodyHtml) : mail.snippet) || ""
  // The API appends an ellipsis at the 160-character snippet limit.
  if (/\d…$/.test(text.trimEnd())) return
  const content = (subject + " " + text)
    .replace(/https?:\/\/\S+|(?:©|copyright)\s*\d{4}/gi, " ")
    .replace(/\s+/g, " ").trim()
  // Security footers may recommend a password reset after a genuine login code.
  const intent = content.split(/如非本人|若非本人|if you (?:did not|didn['’]t) request/i, 1)[0]
  if (unrelated.test(intent)) return

  const matches = Array.from(content.matchAll(/(?<![\w@./‑–-])\d{4,6}(?![\w@/‑–-]|\.\d)/g))
  const code = matches[0]?.[0]
  if (!code || /^(?:19|20)\d{2}$/.test(code) || matches.some(match => match[0] !== code)) return

  const position = matches[0].index!
  if (position >= intent.length) return
  const before = content.slice(0, position).trimEnd()
  const after = content.slice(position + code.length).trimStart()
  if (/(?:输入|輸入)\s*(?:此|该|該)\s*(?:代码|代碼)\s*(?:以)?登[录錄入][：:。!！ ]*$/.test(before)
    || /(?:\bcode(?: to (?:sign|log) in)?|验证码|驗證碼|代碼|代码|登[录錄入][码碼])(?: is|为|為|是)?[：:，,。. !]*$/i.test(before)
    || /(?:\buse|\benter|输入|輸入)[:： ]*$/i.test(before)
    || /^(?:is your (?:netflix )?(?:(?:sign|log)[ -]?in |verification )?code|[为為]您的登[录錄入](?:验证码|驗證碼|代碼))/i.test(after)) return code
}
