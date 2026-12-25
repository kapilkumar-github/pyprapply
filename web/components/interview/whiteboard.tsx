"use client"

import dynamic from "next/dynamic"

import { Skeleton } from "@/components/ui/skeleton"

/** Excalidraw is large, so it is only fetched when the whiteboard is first opened, and only in the browser. */
export const Whiteboard = dynamic(() => import("./whiteboard-inner"), {
  ssr: false,
  loading: () => <Skeleton className="h-full min-h-[24rem] w-full rounded-xl" />,
})
