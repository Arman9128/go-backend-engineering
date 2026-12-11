import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; invitationId: string }>;
};

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id, invitationId } = await context.params;
  if (!isID(id) || !isID(invitationId)) {
    return invalidID("board or invitation");
  }
  return proxyGoAPI(request, `/boards/${id}/invitations/${invitationId}/resend`, "POST");
}
