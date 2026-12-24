import type { Metadata } from "next"

import { InterviewList } from "@/components/interview/interview-list"

export const metadata: Metadata = { title: "Mock interview" }

export default function MockInterviewPage() {
  return <InterviewList />
}
