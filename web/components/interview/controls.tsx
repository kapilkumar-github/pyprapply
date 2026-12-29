"use client"

import { useState } from "react"
import { Hand, Keyboard, Mic, MicOff, Send, SquareCheckBig, X } from "lucide-react"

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
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { CallState, InterviewCall } from "@/lib/interview/call"
import { useInterviewMode } from "@/lib/interview/mode"

/** Mute, "I'm done", "Give me a moment", typed answers, and ending the interview (with a confirmation). */
export function Controls({ call, state, typedOnly }: { call: InterviewCall | null; state: CallState; typedOnly: boolean }) {
  const [typing, setTyping] = useState(typedOnly)
  const [text, setText] = useState("")
  const [confirm, setConfirm] = useState(false)
  const live = !!call && state.status === "live" && state.phase !== "queued"
  const demo = useInterviewMode().demo

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    if (call?.typed(text)) setText("")
  }

  return (
    <div className="space-y-3">
      {typing && (
        <form onSubmit={submit} className="flex items-center gap-2">
          <Input value={text} onChange={(e) => setText(e.target.value)} maxLength={4000} placeholder="Type your answer" aria-label="Type your answer" disabled={!live} autoFocus />
          <Button type="submit" size="icon" aria-label="Send answer" disabled={!live || !text.trim()}>
            <Send />
          </Button>
        </form>
      )}
      <div className="flex flex-wrap items-center justify-center gap-2">
        {!typedOnly && (
          <Button type="button" variant="outline" aria-pressed={state.muted} onClick={() => call?.setMuted(!state.muted)} disabled={!live}>
            {state.muted ? <MicOff data-icon="inline-start" /> : <Mic data-icon="inline-start" />}
            {state.muted ? "Unmute" : "Mute"}
          </Button>
        )}
        <Button type="button" onClick={() => call?.answerDone()} disabled={!live || typedOnly}>
          <SquareCheckBig data-icon="inline-start" />
          I&apos;m done
        </Button>
        <Button type="button" variant="outline" onClick={() => call?.hold()} disabled={!live || typedOnly}>
          <Hand data-icon="inline-start" />
          Give me a moment
        </Button>
        {!typedOnly && (
          <Button type="button" variant="ghost" aria-pressed={typing} onClick={() => setTyping((t) => !t)}>
            <Keyboard data-icon="inline-start" />
            Type
          </Button>
        )}
        <Button type="button" variant="ghost" className="text-destructive hover:text-destructive" onClick={() => setConfirm(true)} disabled={!call || state.status !== "live"}>
          <X data-icon="inline-start" />
          End
        </Button>
      </div>

      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{demo ? "End the demo?" : "End the interview?"}</AlertDialogTitle>
            <AlertDialogDescription>
              {demo ? "The demo closes now and can't be restarted. Its transcript is deleted within an hour." : "The interview closes now and can't be restarted. Your transcript and notes are kept."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep going</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={() => call?.end()}>
              {demo ? "End demo" : "End interview"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
