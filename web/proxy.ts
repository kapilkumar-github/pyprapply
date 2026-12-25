import { NextResponse, type NextRequest } from "next/server"

const LEGACY = /^\/(workspaces|job-match|job-tracker|take|code\/|machine\/|design\/)/

// Fast path only: bounce requests with no session cookie. The app layout still validates the session.
export function proxy(request: NextRequest) {
  // When the retired features are closed (LEGACY_FEATURES=false), their pages lead to Mock interview instead.
  if (process.env.LEGACY_FEATURES === "false" && LEGACY.test(request.nextUrl.pathname)) {
    return NextResponse.redirect(new URL("/mock-interview", request.url))
  }
  if (request.cookies.has("pypr_session")) return NextResponse.next()
  const url = new URL("/login", request.url)
  url.searchParams.set("next", request.nextUrl.pathname)
  return NextResponse.redirect(url)
}

export const config = {
  matcher: ["/resumes/:path*", "/mock-interview/:path*", "/interview/:path*", "/job-match", "/job-tracker/:path*", "/workspaces/:path*", "/take/:path*", "/code/:workspace/:problem", "/machine/:workspace/:session", "/design/:workspace/:board"],
}
