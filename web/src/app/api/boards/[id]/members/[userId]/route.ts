import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; userId: string }>;
};

const uuidPattern =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

async function memberPath(context: RouteContext): Promise<string | Response> {
  const { id, userId } = await context.params;

  if (!isID(id)) {
    return invalidID("board");
  }
  if (!uuidPattern.test(userId)) {
    return invalidID("user");
  }
  return `/boards/${id}/members/${userId}`;
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await memberPath(context);
  return typeof path === "string" ? proxyGoAPI(request, path, "PATCH") : path;
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await memberPath(context);
  return typeof path === "string" ? proxyGoAPI(request, path, "DELETE") : path;
}
