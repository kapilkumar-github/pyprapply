import { Suspense } from "react"
import type { Metadata } from "next"

import { InterviewRoom } from "@/components/interview/room"
import { Skeleton } from "@/components/ui/skeleton"

export const metadata: Metadata = { title: "Interview" }

async function Room({ params }: { params: PageProps<"/interview/[id]">["params"] }) {
  const { id } = await params
  return <InterviewRoom id={id} />
}

export default function InterviewPage({ params }: PageProps<"/interview/[id]">) {
  return (
    <Suspense
      fallback={
        <div className="mx-auto w-full max-w-5xl space-y-4 px-4 py-12" aria-busy="true">
          <Skeleton className="h-8 w-64" />
          <Skeleton className="h-40 w-full rounded-xl" />
        </div>
      }
    >
      <Room params={params} />
    </Suspense>
  )
}
