import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!isID(id)) {
    return invalidID("project");
  }
  return proxyGoAPI(request, `/projects/${id}/analytics`, "GET");
}
