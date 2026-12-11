import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

async function projectPath(context: RouteContext): Promise<string | null> {
  const { id } = await context.params;
  return isID(id) ? `/projects/${id}` : null;
}

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await projectPath(context);
  return path ? proxyGoAPI(request, path, "GET") : invalidID("project");
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await projectPath(context);
  return path ? proxyGoAPI(request, path, "PATCH") : invalidID("project");
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await projectPath(context);
  return path ? proxyGoAPI(request, path, "DELETE") : invalidID("project");
}
