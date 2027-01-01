import * as React from "react"
import { Check, Copy, KeyRound } from "lucide-react"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export function CopyLoginCode({ code }: { code: string }) {
  const [status, setStatus] = React.useState<"idle" | "pending" | "success" | "failed">("idle")
  React.useEffect(() => {
    if (status !== "success" && status !== "failed") return
    const timer = window.setTimeout(() => setStatus("idle"), 1800)
    return () => window.clearTimeout(timer)
  }, [status])

  async function copy() {
    if (status === "pending") return
    setStatus("pending")
    try {
      await navigator.clipboard.writeText(code)
      setStatus("success")
    } catch {
      setStatus("failed")
    }
  }

  const copied = status === "success"
  const feedback = copied ? "已复制" : status === "failed" ? "复制失败" : ""
  return (
    <Button type="button" variant="outline" onClick={event => { event.stopPropagation(); void copy() }} aria-label={`${feedback || "复制验证码"} ${code}`}
      className={cn(
        "relative h-[22px] shrink-0 gap-1.5 rounded-md px-2 py-0 text-xs text-foreground hover:text-foreground after:absolute after:inset-x-0 after:-top-0.5 after:-bottom-2 [&_svg]:size-[13px]",
        copied
          ? "border-green-600/35 bg-green-100 hover:bg-green-100 dark:border-green-400/40 dark:bg-green-400/15 dark:hover:bg-green-400/15 [&_svg]:text-green-700 dark:[&_svg]:text-green-400"
          : "border-foreground/20 bg-foreground/[0.03] hover:bg-foreground/10"
      )}>
      <KeyRound className={copied ? undefined : "text-primary"} />
      <span aria-live="polite" className={status === "failed" ? "text-destructive" : "sr-only"}>{feedback}</span>
      <strong className="font-mono text-xs tracking-wide">{code}</strong>
      {copied ? <Check /> : <Copy className="text-muted-foreground" />}
    </Button>
  )
}
