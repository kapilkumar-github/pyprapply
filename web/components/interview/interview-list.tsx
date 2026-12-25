"use client"

import { useState } from "react"
import Link from "next/link"
import { BotMessageSquare, Play, Trash2 } from "lucide-react"
import { toast } from "sonner"

import { useVerified, verifyFirst } from "@/components/app/verify-email"
import { EmptyState } from "@/components/common/empty-state"
import { PageHeader } from "@/components/common/page-header"
import { StartInterviewPanel } from "@/components/interview/start-panel"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError } from "@/lib/api/client"
import {
  levelLabel,
  roundLabel,
  useDeleteInterview,
  useInterviews,
  type Interview,
  type InterviewStatus,
} from "@/lib/api/interviews"
import { timeAgo } from "@/lib/resume/format"

const STATUS: Record<InterviewStatus, { label: string; tone: "secondary" | "default" | "outline" | "destructive" }> = {
  draft: { label: "Preparing", tone: "outline" },
  ready: { label: "Ready to start", tone: "default" },
  queued: { label: "Waiting", tone: "outline" },
  live: { label: "In progress", tone: "default" },
  ended: { label: "Finished", tone: "secondary" },
  failed: { label: "Failed", tone: "destructive" },
}

function Row({ item, onDelete }: { item: Interview; onDelete: (i: Interview) => void }) {
  const s = STATUS[item.status]
  const open = item.status === "ready" || item.status === "live"
  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <div className="min-w-0 flex-1">
        <Link href={open ? `/interview/${item.id}` : `/mock-interview/${item.id}`} className="block truncate text-sm font-semibold outline-none hover:underline focus-visible:underline">
          {roundLabel(item.round)}
          {item.company && <span className="font-normal text-muted-foreground"> · {item.company}</span>}
        </Link>
        <p className="truncate text-xs text-muted-foreground">
          {levelLabel(item.level)} · {item.minutes} min · {timeAgo(item.createdAt)}
        </p>
      </div>
      <Badge variant={s.tone} className="shrink-0">
        {s.label}
      </Badge>
      <div className="flex shrink-0 items-center gap-1">
        {open && (
          <Button asChild size="sm" variant="outline">
            <Link href={`/interview/${item.id}`}>
              <Play data-icon="inline-start" />
              {item.status === "live" ? "Continue" : "Start"}
            </Link>
          </Button>
        )}
        <Button type="button" size="icon-sm" variant="ghost" aria-label={`Delete ${roundLabel(item.round)} interview`} onClick={() => onDelete(item)}>
          <Trash2 />
        </Button>
      </div>
    </li>
  )
}

export function InterviewList() {
  const list = useInterviews()
  const remove = useDeleteInterview()
  const verified = useVerified()
  const [panel, setPanel] = useState(false)
  const [deleting, setDeleting] = useState<Interview | null>(null)

  const openPanel = () => (verified ? setPanel(true) : verifyFirst())
  const startButton = (
    <Button type="button" onClick={openPanel}>
      <BotMessageSquare data-icon="inline-start" />
      Start interview
    </Button>
  )

  return (
    <div className="space-y-6 p-4 sm:p-6">
      <PageHeader
        title="Mock interview"
        description="Speak with an AI interviewer who asks about your real experience, follows up, and challenges vague answers."
        actions={startButton}
      />

      {list.isPending ? (
        <div className="space-y-2" aria-busy="true">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-14 w-full rounded-xl" />
          ))}
        </div>
      ) : list.isError ? (
        list.error instanceof ApiError && list.error.status === 404 ? (
          <EmptyState icon={BotMessageSquare} title="Interviews aren't open for your account yet" description="They are being tested with a small group first." />
        ) : (
          <EmptyState
            icon={BotMessageSquare}
            title="Couldn't load your interviews"
            description="Check your connection and try again."
            action={
              <Button type="button" variant="outline" onClick={() => list.refetch()}>
                Try again
              </Button>
            }
          />
        )
      ) : list.data.length === 0 ? (
        <EmptyState
          icon={BotMessageSquare}
          title="Practise a real interview"
          description="Choose a resume and a round. You talk, the interviewer listens, follows up, and pushes on anything vague."
          action={startButton}
        />
      ) : (
        <ul className="divide-y rounded-xl border bg-card shadow-xs">
          {list.data.map((item) => (
            <Row key={item.id} item={item} onDelete={setDeleting} />
          ))}
        </ul>
      )}

      <StartInterviewPanel open={panel} onOpenChange={setPanel} />

      <AlertDialog open={!!deleting} onOpenChange={(o) => !o && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this interview?</AlertDialogTitle>
            <AlertDialogDescription>
              This permanently deletes the transcript and your notes from it. You can&apos;t undo this.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() =>
                deleting &&
                remove.mutate(deleting.id, {
                  onSuccess: () => toast.success("Interview deleted"),
                  onError: () => toast.error("Couldn't delete it. Try again."),
                })
              }
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
