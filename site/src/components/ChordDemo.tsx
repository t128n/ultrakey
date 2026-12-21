import { useEffect, useState } from "react"

import { Card } from "@/components/ui/card"
import { Kbd, KbdGroup } from "@/components/ui/kbd"
import { Separator } from "@/components/ui/separator"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"

type Platform = "macos" | "windows" | "linux"

type Mod = { label: string; name: string }

// Default chords, as shipped (README "Behavior"). Windows omits Win on
// purpose: the full four-modifier chord is the Office key.
const chords: Record<Platform, Mod[]> = {
  macos: [
    { label: "⌃", name: "Control" },
    { label: "⌥", name: "Option" },
    { label: "⇧", name: "Shift" },
    { label: "⌘", name: "Command" },
  ],
  windows: [
    { label: "Ctrl", name: "Ctrl" },
    { label: "Alt", name: "Alt" },
    { label: "Shift", name: "Shift" },
  ],
  linux: [
    { label: "Ctrl", name: "Ctrl" },
    { label: "Alt", name: "Alt" },
    { label: "Shift", name: "Shift" },
    { label: "Super", name: "Super" },
  ],
}

function detectPlatform(): Platform {
  const nav = navigator as Navigator & {
    userAgentData?: { platform?: string }
  }
  const p = (nav.userAgentData?.platform || navigator.platform || "").toLowerCase()
  if (p.includes("mac")) return "macos"
  if (p.includes("win")) return "windows"
  if (p.includes("linux") || p.includes("x11")) return "linux"
  return "macos"
}

function isTyping(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) return false
  return (
    target.isContentEditable ||
    ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName)
  )
}

export function ChordDemo() {
  const [platform, setPlatform] = useState<Platform>("macos")
  const [key, setKey] = useState("K")

  useEffect(() => {
    setPlatform(detectPlatform())
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isTyping(e.target)) return
      if (/^[a-z0-9]$/i.test(e.key)) setKey(e.key.toUpperCase())
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  const mods = chords[platform]
  const spoken = [...mods.map((m) => m.name), key].join(" + ")

  return (
    <Card className="not-content gap-0 py-0">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b px-4 py-3">
        <span className="text-sm font-medium text-muted-foreground">
          Default chord
        </span>
        <Tabs
          value={platform}
          onValueChange={(v) => setPlatform(v as Platform)}
        >
          <TabsList>
            <TabsTrigger value="macos">macOS</TabsTrigger>
            <TabsTrigger value="windows">Windows</TabsTrigger>
            <TabsTrigger value="linux">Linux</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      <div className="grid gap-4 px-4 py-5 text-sm">
        <Row label="Hold">
          <KbdGroup>
            <Kbd>Caps Lock</Kbd>
            <span className="text-muted-foreground">+</span>
            <Kbd
              key={key}
              className="min-w-6 animate-in text-foreground duration-150 fade-in zoom-in-95"
            >
              {key}
            </Kbd>
          </KbdGroup>
        </Row>
        <Row label="App receives">
          <KbdGroup aria-label={spoken}>
            {mods.map((m) => (
              <Kbd key={m.name} title={m.name} aria-hidden>
                {m.label}
              </Kbd>
            ))}
            <Kbd aria-hidden className="min-w-6 text-foreground">
              {key}
            </Kbd>
          </KbdGroup>
        </Row>
        <p className="sr-only" aria-live="polite">
          Caps Lock + {key} sends {spoken}
        </p>
        <Separator />
        <Row label="Tap alone">
          <span className="flex items-center gap-2">
            <Kbd>Esc</Kbd>
            <span className="text-muted-foreground">
              or Caps Lock, set in Tap action
            </span>
          </span>
        </Row>
      </div>

      <div className="border-t px-4 py-2.5 text-xs text-muted-foreground">
        Press any letter or digit to change the key.
      </div>
    </Card>
  )
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid items-center gap-1.5 sm:grid-cols-[8rem_1fr] sm:gap-4">
      <span className="text-muted-foreground">{label}</span>
      <div>{children}</div>
    </div>
  )
}
