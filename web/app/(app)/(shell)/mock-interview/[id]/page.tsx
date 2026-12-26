import { Suspense } from "react"
import type { Metadata } from "next"

import { ReportView } from "@/components/interview/report"
import { Skeleton } from "@/components/ui/skeleton"

export const metadata: Metadata = { title: "Interview feedback" }

async function Report({ params }: { params: PageProps<"/mock-interview/[id]">["params"] }) {
  const { id } = await params
  return <ReportView id={id} />
}

export default function MockInterviewReportPage({ params }: PageProps<"/mock-interview/[id]">) {
  return (
    <Suspense fallback={<Skeleton className="mx-auto m-6 h-64 w-full max-w-3xl rounded-xl" />}>
      <Report params={params} />
    </Suspense>
  )
}
