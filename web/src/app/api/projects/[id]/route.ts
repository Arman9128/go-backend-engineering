import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

async function projectPath(context: RouteContext): Promise<string | null> {
  const { id } = await context.params;
  return /^[1-9]\d*$/.test(id) ? `/projects/${id}` : null;
}

function invalidID(): Response {
  return Response.json({ error: "Invalid project ID" }, { status: 400 });
}

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await projectPath(context);
  return path ? proxyGoAPI(request, path, "GET") : invalidID();
}

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await projectPath(context);
  return path ? proxyGoAPI(request, path, "PATCH") : invalidID();
}

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const path = await projectPath(context);
  return path ? proxyGoAPI(request, path, "DELETE") : invalidID();
}
