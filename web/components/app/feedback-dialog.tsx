"use client"

import { useState } from "react"
import { usePathname } from "next/navigation"
import { Bug, Lightbulb, MessageSquare, Star } from "lucide-react"
import { toast } from "sonner"

import { FormAlert } from "@/components/common/form-alert"
import { SubmitButton } from "@/components/common/submit-button"
import { TextField } from "@/components/common/text-field"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Textarea } from "@/components/ui/textarea"
import { errorMessage, fieldErrors } from "@/lib/api/client"
import { useSendFeedback, type FeedbackKind } from "@/lib/api/feedback"
import { cn } from "@/lib/utils"

const kinds = [
  { id: "bug", label: "Report a bug", description: "Something is broken or confusing.", icon: Bug },
  { id: "feature", label: "Request a feature", description: "Something you wish it did.", icon: Lightbulb },
  { id: "feedback", label: "Give feedback", description: "Tell us how it's going.", icon: MessageSquare },
] as const satisfies readonly { id: FeedbackKind; label: string; description: string; icon: React.ElementType }[]

const copy: Record<FeedbackKind, { title: string; titlePlaceholder: string; bodyLabel: string; bodyPlaceholder: string; success: string }> = {
  bug: {
    title: "What went wrong?",
    titlePlaceholder: "e.g. PDF download fails",
    bodyLabel: "What happened",
    bodyPlaceholder: "What did you do, what did you expect, and what happened instead?",
    success: "Thanks, we'll look into it.",
  },
  feature: {
    title: "What should we build?",
    titlePlaceholder: "e.g. Export to Google Docs",
    bodyLabel: "Why it would help",
    bodyPlaceholder: "Describe what you'd like and how you'd use it.",
    success: "Thanks, we've noted the request.",
  },
  feedback: {
    title: "Title (optional)",
    titlePlaceholder: "e.g. Templates",
    bodyLabel: "Your feedback",
    bodyPlaceholder: "What's working, and what isn't?",
    success: "Thanks for the feedback.",
  },
}

/** Sends a bug report, feature request or feedback to the team. Plain text on purpose: it is read by us, not rendered as a document. */
export function FeedbackDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const pathname = usePathname()
  const send = useSendFeedback()
  const [kind, setKind] = useState<FeedbackKind>("bug")
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")
  const [rating, setRating] = useState<number | undefined>()
  const errors = fieldErrors(send.error)
  const text = copy[kind]

  function change(next: boolean) {
    onOpenChange(next)
    if (!next) {
      setKind("bug")
      setTitle("")
      setBody("")
      setRating(undefined)
      send.reset()
    }
  }

  return (
    <Dialog open={open} onOpenChange={change}>
      <DialogContent className="sm:max-w-lg">
        <form
          noValidate
          onSubmit={(e) => {
            e.preventDefault()
            send.mutate(
              { kind, title, body, rating: kind === "feedback" ? rating : undefined, page: pathname },
              {
                onSuccess: () => {
                  toast.success(text.success)
                  change(false)
                },
              },
            )
          }}
        >
          <DialogHeader>
            <DialogTitle>Help us improve</DialogTitle>
            <DialogDescription>We read every message. Don&apos;t include passwords or other secrets.</DialogDescription>
          </DialogHeader>
          <FieldGroup className="py-5">
            <FormAlert message={errorMessage(send.error)} />
            <Field>
              <FieldLabel id="feedback-kind-label">Type</FieldLabel>
              <div role="radiogroup" aria-labelledby="feedback-kind-label" className="grid gap-2 sm:grid-cols-3">
                {kinds.map((k) => (
                  <button
                    key={k.id}
                    type="button"
                    role="radio"
                    aria-checked={kind === k.id}
                    onClick={() => setKind(k.id)}
                    className={cn(
                      "flex flex-col items-start gap-1 rounded-xl border p-3 text-left transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                      kind === k.id ? "border-primary bg-accent ring-1 ring-primary" : "hover:bg-muted",
                    )}
                  >
                    <k.icon className="size-4 text-primary" />
                    <span className="text-xs font-semibold">{k.label}</span>
                    <span className="text-xs text-muted-foreground">{k.description}</span>
                  </button>
                ))}
              </div>
            </Field>
            <TextField
              id="feedback-title"
              label={text.title}
              placeholder={text.titlePlaceholder}
              maxLength={120}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              error={errors.title}
            />
            <Field data-invalid={errors.body ? true : undefined}>
              <FieldLabel htmlFor="feedback-body">{text.bodyLabel}</FieldLabel>
              <Textarea
                id="feedback-body"
                rows={5}
                maxLength={4000}
                placeholder={text.bodyPlaceholder}
                value={body}
                onChange={(e) => setBody(e.target.value)}
                aria-invalid={errors.body ? true : undefined}
                aria-describedby={errors.body ? "feedback-body-error" : undefined}
              />
              {errors.body && <FieldError id="feedback-body-error">{errors.body}</FieldError>}
            </Field>
            {kind === "feedback" && (
              <Field>
                <FieldLabel id="feedback-rating-label">How is it so far? (optional)</FieldLabel>
                <div role="radiogroup" aria-labelledby="feedback-rating-label" className="flex gap-1">
                  {[1, 2, 3, 4, 5].map((n) => (
                    <button
                      key={n}
                      type="button"
                      role="radio"
                      aria-checked={rating === n}
                      aria-label={`${n} out of 5`}
                      onClick={() => setRating(rating === n ? undefined : n)}
                      className="rounded-md p-1 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
                    >
                      <Star
                        className={cn("size-6", rating !== undefined && n <= rating ? "fill-warning text-warning" : "text-muted-foreground")}
                      />
                    </button>
                  ))}
                </div>
                {errors.rating && <FieldError>{errors.rating}</FieldError>}
              </Field>
            )}
            <FieldDescription>The page you are on is included so we can find the problem.</FieldDescription>
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => change(false)}>
              Cancel
            </Button>
            <SubmitButton pending={send.isPending}>Send</SubmitButton>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
