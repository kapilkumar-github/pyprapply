import Link from "next/link"

import { Logo } from "@/components/brand/logo"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

/**
 * The top of every demo screen except the live call (which has its own header): the logo, and a way to log in. It is as wide as the screen
 * under it: the narrow form and end screens, or the wide preparation screen.
 */
export function DemoBar({ wide = false }: { wide?: boolean }) {
  return (
    <header className="sticky top-0 z-40 border-b bg-card">
      <div className={cn("mx-auto flex h-14 w-full items-center justify-between gap-4 px-4", wide ? "max-w-5xl" : "max-w-2xl")}>
        <Logo />
        <nav aria-label="Account">
          <Button asChild variant="outline" size="sm">
            <Link href="/login">Log in</Link>
          </Button>
        </nav>
      </div>
    </header>
  )
}
