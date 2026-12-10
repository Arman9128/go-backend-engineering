import { Suspense } from "react";
import { connection } from "next/server";
import { headers } from "next/headers";
import Link from "next/link";
import { goAPI } from "@/lib/server/go-api";
import AcceptInvitationForm, {
  type InvitationDetails,
} from "@/components/auth/accept-invitation-form";

type RouteContext = {
  params: Promise<{ token: string }>;
};

function InvalidInvitation({ message }: { message: string }) {
  return (
    <main className="auth-page">
      <section className="auth-card">
        <div className="auth-heading">
          <h1>Invitation unavailable</h1>
          <p>{message}</p>
        </div>
        <p className="auth-switch">
          Already have an account? <Link href="/login">Sign in</Link>
        </p>
      </section>
    </main>
  );
}

async function InvitePage({ params }: RouteContext) {
  const { token } = await params;
  await connection();

  if (!/^[A-Za-z0-9_-]{20,100}$/.test(token)) {
    return <InvalidInvitation message="This invitation link is invalid, expired or already used. Ask the board owner for a new one." />;
  }

  // The page is public: the token in the link is the only credential.
  // Lookups are rate limited per client, so pass on the client address.
  const forwardedFor = (await headers()).get("x-forwarded-for");
  const response = await goAPI(`/auth/invitations/${token}`, {
    headers: forwardedFor ? { "x-forwarded-for": forwardedFor } : undefined,
  });
  if (response.status === 404) {
    return <InvalidInvitation message="This invitation link is invalid, expired or already used. Ask the board owner for a new one." />;
  }
  if (response.status === 429) {
    return <InvalidInvitation message="Too many attempts. Please try again later." />;
  }
  if (!response.ok) {
    throw new Error("Unable to load the invitation");
  }
  const invitation = (await response.json()) as InvitationDetails;

  return <AcceptInvitationForm token={token} invitation={invitation} />;
}

export default function Page(props: RouteContext) {
  return (
    <Suspense fallback={<main className="auth-page">Loading invitation...</main>}>
      <InvitePage {...props} />
    </Suspense>
  );
}
