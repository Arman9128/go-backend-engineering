import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; commentId: string }>;
};

const positiveID = /^[1-9]\d*$/;

async function commentPath(context: RouteContext): Promise<string | null> {
  const { id, commentId } = await context.params;
  if (!positiveID.test(id) || !positiveID.test(commentId)) {
    return null;
  }
  return `/tasks/${id}/comments/${commentId}`;
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await commentPath(context);
  if (!path) {
    return Response.json({ error: "Invalid comment ID" }, { status: 400 });
  }
  return proxyGoAPI(request, path, "PATCH");
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await commentPath(context);
  if (!path) {
    return Response.json({ error: "Invalid comment ID" }, { status: 400 });
  }
  return proxyGoAPI(request, path, "DELETE");
}
