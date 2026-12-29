"use client"

import { useCallback, useMemo, useSyncExternalStore } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { DEMO_NOTICE_SHORT, DEMO_PRIVACY } from "@/components/demo/copy"
import { DemoBar } from "@/components/demo/demo-bar"
import { DemoEnd } from "@/components/demo/demo-end"
import { DemoStart } from "@/components/demo/demo-start"
import { InterviewRoom } from "@/components/interview/room"
import { Skeleton } from "@/components/ui/skeleton"
import { demoOptionsKey } from "@/lib/api/demo"
import { InterviewModeProvider, type InterviewMode } from "@/lib/interview/mode"

// The demo being run is kept for this tab, so a refresh comes back to it. The server's clock is what counts: coming back adds no time.
const KEY = "pypr.demo.interview"
const listeners = new Set<() => void>()
const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => listeners.delete(fn)
}
const read = () => window.sessionStorage.getItem(KEY)
const write = (id: string | null) => {
  if (id) window.sessionStorage.setItem(KEY, id)
  else window.sessionStorage.removeItem(KEY)
  listeners.forEach((l) => l())
}

/** The whole demo: the form, then the same preparation screen and live call as a signed-in interview, then its end. */
export function DemoInterview() {
  const qc = useQueryClient()
  const id = useSyncExternalStore(subscribe, read, () => undefined)
  const again = useCallback(() => {
    write(null)
    void qc.invalidateQueries({ queryKey: demoOptionsKey })
  }, [qc])

  const mode = useMemo<InterviewMode>(
    () => ({
      base: "/demo/interviews",
      demo: true,
      tools: ["conversation", "notes", "engine"],
      exit: { label: "Back to the start", go: again },
      header: <DemoBar wide />,
      notice: DEMO_NOTICE_SHORT,
      privacy: DEMO_PRIVACY,
      end: (detail) => <DemoEnd detail={detail} onAgain={again} />,
    }),
    [again],
  )

  return (
    <InterviewModeProvider value={mode}>
      {id === undefined ? (
        <div className="mx-auto w-full max-w-2xl space-y-4 px-4 py-12" aria-busy="true">
          <Skeleton className="h-8 w-64" />
          <Skeleton className="h-40 w-full rounded-xl" />
        </div>
      ) : id ? (
        <InterviewRoom id={id} />
      ) : (
        <DemoStart onCreated={(i) => write(i.id)} />
      )}
    </InterviewModeProvider>
  )
}
