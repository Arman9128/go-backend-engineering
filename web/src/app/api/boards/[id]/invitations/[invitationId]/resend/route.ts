import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; invitationId: string }>;
};

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id, invitationId } = await context.params;
  if (!/^[1-9]\d*$/.test(id) || !/^[1-9]\d*$/.test(invitationId)) {
    return Response.json({ error: "Invalid ID" }, { status: 400 });
  }
  return proxyGoAPI(request, `/boards/${id}/invitations/${invitationId}/resend`, "POST");
}
