import type { ReactNode } from "react"

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"

export type Shot = { id: string; label: string; caption: string }

// Images arrive as Astro named slots (one per shot id), so Astro still
// optimizes them; this island only owns the tab state.
export function ScreenshotTabs({
  shots,
  ...slots
}: { shots: Shot[]; [slot: string]: unknown }) {
  return (
    <Tabs defaultValue={shots[0]?.id} className="min-w-0 gap-4">
      <div className="-mx-1 max-w-full min-w-0 overflow-x-auto px-1 pb-1">
        <TabsList aria-label="Screenshots">
          {shots.map((s) => (
            <TabsTrigger key={s.id} value={s.id} className="px-2.5">
              {s.label}
            </TabsTrigger>
          ))}
        </TabsList>
      </div>
      {shots.map((s) => (
        <TabsContent
          key={s.id}
          value={s.id}
          className="grid items-center gap-6 md:grid-cols-[minmax(0,34rem)_1fr] md:gap-10"
        >
          <div>{slots[s.id] as ReactNode}</div>
          <div className="flex flex-col gap-1.5 text-sm/relaxed">
            <span className="text-base font-medium text-foreground">
              {s.label}
            </span>
            <span className="text-muted-foreground">{s.caption}</span>
          </div>
        </TabsContent>
      ))}
    </Tabs>
  )
}
