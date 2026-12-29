import type { Metadata } from "next"
import Link from "next/link"

import { BuiltBy } from "@/components/brand/built-by"
import { Logo } from "@/components/brand/logo"

export const metadata: Metadata = {
  title: "Privacy policy · pypr",
  description: "What pypr collects, why, and what it never does.",
}

const UPDATED = "29 December 2026"

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="space-y-3">
      <h2 className="text-xl font-semibold">{title}</h2>
      <div className="space-y-3 text-muted-foreground [&_li]:ml-5 [&_li]:list-disc [&_strong]:text-foreground">{children}</div>
    </section>
  )
}

export default function PrivacyPage() {
  return (
    <div className="flex min-h-screen flex-col">
      <header className="border-b py-4">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-6">
          <Logo />
          <Link href="/login" className="text-sm font-medium underline-offset-4 hover:underline">Sign in</Link>
        </div>
      </header>
      <main className="mx-auto w-full max-w-3xl flex-1 space-y-8 px-6 py-12 leading-relaxed">
        <div className="space-y-2">
          <h1 className="text-3xl font-bold">Privacy policy</h1>
          <p className="text-sm text-muted-foreground">Last updated {UPDATED}. Applies to the pypr website.</p>
        </div>

        <Section title="Summary">
          <ul>
            <li>We keep your account, your resumes and your mock interviews so the service works for you.</li>
            <li>Your voice in a mock interview is <strong>not stored</strong>.</li>
            <li>We do not sell your data, show ads, or use it for anything unrelated to running pypr.</li>
          </ul>
        </Section>

        <Section title="What the website handles">
          <ul>
            <li><strong>Account:</strong> name, email address, and a hashed password.</li>
            <li><strong>Content you add:</strong> resumes, and mock interviews (the transcript, your notes, and the written feedback).</li>
            <li><strong>Sessions:</strong> a session cookie to keep you signed in.</li>
          </ul>
        </Section>

        <Section title="Mock interviews">
          <ul>
            <li><strong>Your voice</strong> is processed on our server to turn it into text and to speak the interviewer&apos;s replies. It is <strong>not stored</strong>.</li>
            <li><strong>What is saved:</strong> the transcript of what you and the interviewer said, your notes, the interview&apos;s settings (round, length, level, company), timing details of the call, and the written feedback. They stay in your account until you delete the interview.</li>
            <li><strong>What goes to an AI provider:</strong> the text of your answers, your notes, and parts of your resume and the job description you chose go to a language model through OpenRouter, to write the interviewer&apos;s questions and the feedback. We remove your email address, phone number, links and address from the resume text first, and ask providers that keep prompts not to be used.</li>
            <li><strong>Your camera</strong>, if you turn it on, only shows you to yourself. The video stays in your browser. It is never sent, recorded or analysed.</li>
            <li><strong>Usage records:</strong> for each interview we keep how many minutes it used and the number and cost of model calls, so we can apply the monthly allowance and our daily limits.</li>
            <li><strong>Delete it:</strong> deleting an interview removes its transcript, notes, timing details and feedback. The minutes it used stay counted in your allowance.</li>
          </ul>
        </Section>

        <Section title="The public demo interview">
          <p>The demo page (<Link href="/demo-interview" className="underline underline-offset-4">/demo-interview</Link>) is a two-minute mock interview you can try with no account.</p>
          <ul>
            <li><strong>A cookie:</strong> one cookie of its own, used only by the demo, that lasts a day. It holds a random code, and we keep only a fingerprint of it, so we can count how many demos one browser has started. It does not sign you in.</li>
            <li><strong>Your network address:</strong> we keep a keyed fingerprint of it, not the address, for two days, to limit how many demos one network can start. We also keep daily totals: how many demos and uploads, the minutes spoken and what the models cost. They identify no one.</li>
            <li><strong>A resume you upload</strong> is not saved. It is read once; only the text of your work, without your email address, phone number, links and address, is kept for the interview, and it is deleted when the call ends.</li>
            <li><strong>Your voice</strong> is processed on our server and is not stored. The text of your answers, your notes and the work on the resume go to a language model through OpenRouter, as in a signed-in interview.</li>
            <li><strong>The transcript and your notes</strong> belong to a temporary guest, and are deleted within an hour of the call ending. A guest you never used is deleted within a day. There is no written feedback.</li>
            <li><strong>The sample resume</strong> belongs to the person who runs this site. You can talk about the work on it. The interviewer is told not to give out their contact details, and they are never sent to the interviewer or to your browser.</li>
          </ul>
        </Section>

        <Section title="Who else sees data">
          <p>We use a few providers to run the service. Each receives only what its job needs.</p>
          <ul>
            <li><strong>Database hosting</strong> (PostgreSQL) stores your account and content.</li>
            <li><strong>Email delivery</strong> (Resend) receives your email address to send verification and password-reset messages.</li>
            <li><strong>AI features</strong> (via OpenRouter): when you use a feature such as resume parsing or a mock interview, the text needed for that request, for example resume or job description text, is sent to a language model. Nothing is sent unless you use such a feature.</li>
          </ul>
          <p>We do not sell or rent personal data, and we do not share it for advertising.</p>
        </Section>

        <Section title="How long we keep it and your choices">
          <p>Account content stays until you delete it or ask us to delete your account. You can delete resumes and interviews inside the app. To have your account and data erased, contact us using the link below.</p>
        </Section>

        <Section title="Security">
          <p>Traffic uses HTTPS. Passwords are stored hashed.</p>
        </Section>

        <Section title="Children">
          <p>pypr is not directed at children under 16.</p>
        </Section>

        <Section title="Changes and contact">
          <p>If this policy changes, we will update the date above. Questions or deletion requests: message the author through the LinkedIn link in the footer.</p>
        </Section>
      </main>
      <footer className="border-t py-8">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-6">
          <BuiltBy />
          <Link href="/" className="text-xs text-muted-foreground hover:text-foreground">Home</Link>
        </div>
      </footer>
    </div>
  )
}
