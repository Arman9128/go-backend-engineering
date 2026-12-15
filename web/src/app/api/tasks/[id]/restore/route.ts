import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

// POST /api/tasks/{id}/restore: returns an archived task to its column
// (owners, editors and administrators).
export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;

  if (!isID(id)) {
    return invalidID("task");
  }

  return proxyGoAPI(request, `/tasks/${id}/restore`, "POST");
}
