import type { Metadata } from "next"

import { DemoInterview } from "@/components/demo/demo-interview"

// Opened from a link on a resume, not from search.
export const metadata: Metadata = {
  title: "Try a mock interview",
  description: "A two-minute spoken mock interview with an AI hiring manager. No account needed.",
  robots: { index: false, follow: false },
}

export default function DemoInterviewPage() {
  return (
    <div className="flex min-h-dvh flex-col bg-background">
      <DemoInterview />
    </div>
  )
}
