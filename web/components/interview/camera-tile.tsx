"use client"

import { useEffect, useRef, useState } from "react"
import { EyeOff, Video, VideoOff } from "lucide-react"

import { Button } from "@/components/ui/button"
import { cameraSupported, type Camera } from "@/lib/interview/camera"
import { cn } from "@/lib/utils"

export const CAMERA_NOTE = "Optional. Your camera only shows you to yourself, to make this feel like a real interview. Video stays in your browser. It's never sent or recorded."

/** A small mirrored preview of the person, which can be moved by dragging (or the arrow keys) and hidden. */
export function CameraTile({ camera, className }: { camera: Camera; className?: string }) {
  const video = useRef<HTMLVideoElement>(null)
  // Hidden belongs to one stream: switching the camera off and on again makes a new stream, so it shows again.
  const [hiddenStream, setHiddenStream] = useState<MediaStream | null>(null)
  const hidden = !!camera.stream && hiddenStream === camera.stream
  const [pos, setPos] = useState({ x: 0, y: 0 })
  const drag = useRef<{ x: number; y: number; px: number; py: number } | null>(null)

  useEffect(() => {
    if (video.current) video.current.srcObject = camera.stream
  }, [camera.stream])

  if (!camera.on || hidden) return null
  return (
    <div
      role="group"
      aria-label="Your camera preview, shown only to you"
      tabIndex={0}
      onKeyDown={(e) => {
        const step = e.shiftKey ? 40 : 12
        const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key]
        if (d) {
          e.preventDefault()
          setPos((p) => ({ x: p.x + d[0], y: p.y + d[1] }))
        }
      }}
      onPointerDown={(e) => {
        if ((e.target as HTMLElement).closest("button")) return
        e.currentTarget.setPointerCapture(e.pointerId)
        drag.current = { x: e.clientX, y: e.clientY, px: pos.x, py: pos.y }
      }}
      onPointerMove={(e) => drag.current && setPos({ x: drag.current.px + e.clientX - drag.current.x, y: drag.current.py + e.clientY - drag.current.y })}
      onPointerUp={() => (drag.current = null)}
      style={{ transform: `translate(${pos.x}px, ${pos.y}px)` }}
      className={cn("group relative w-36 cursor-grab touch-none overflow-hidden rounded-xl border bg-card shadow-md outline-none active:cursor-grabbing focus-visible:ring-3 focus-visible:ring-ring/50 sm:w-44", className)}
    >
      <video ref={video} autoPlay muted playsInline className="aspect-[4/3] w-full -scale-x-100 object-cover" />
      <Button type="button" size="icon-xs" variant="secondary" className="absolute top-1 right-1 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 max-sm:opacity-100" aria-label="Hide my camera preview" onClick={() => setHiddenStream(camera.stream)}>
        <EyeOff />
      </Button>
    </div>
  )
}

/** The camera switch, for the preparation screen and the call. */
export function CameraButton({ camera, size = "default" }: { camera: Camera; size?: "default" | "sm" }) {
  if (!cameraSupported()) return null
  return (
    <div className="space-y-1">
      <Button type="button" variant="outline" size={size} aria-pressed={camera.on} disabled={camera.busy} onClick={camera.toggle}>
        {camera.on ? <VideoOff data-icon="inline-start" /> : <Video data-icon="inline-start" />}
        {camera.on ? "Turn camera off" : "Turn camera on"}
      </Button>
      {camera.error && (
        <p role="alert" className="text-xs text-destructive">
          {camera.error}
        </p>
      )}
    </div>
  )
}
