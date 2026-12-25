"use client"

import { Download, Info } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useFeatures } from "@/lib/api/interviews"

/**
 * Shown only to people who have data in the retired features (workspaces, practice, the job tracker, job match), once those are closed:
 * what happened, the date, and a download of everything they stored there.
 */
export function LegacyNotice() {
  const f = useFeatures()
  if (!f.data || f.data.legacy || !f.data.hasLegacyData) return null
  const date = f.data.retiredOn ? new Date(f.data.retiredOn).toLocaleDateString(undefined, { day: "numeric", month: "long", year: "numeric" }) : null
  return (
    <div role="status" className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2 border-b bg-accent px-4 py-2.5 text-sm" data-print="hide">
      <Info className="size-4 shrink-0 text-accent-foreground" aria-hidden />
      <p className="min-w-0 flex-1">
        <span className="font-semibold">Workspaces, practice tests, the job tracker and job match{date ? ` closed on ${date}` : " have closed"}.</span>{" "}
        <span className="text-muted-foreground">Your resumes and mock interviews are unchanged. You can download everything you stored in the closed features.</span>
      </p>
      <Button asChild size="sm" variant="outline">
        <a href="/api/me/export" download>
          <Download data-icon="inline-start" />
          Download my data
        </a>
      </Button>
    </div>
  )
}
