<?php

namespace App\Http\Controllers;

use App\Bench\Dataset;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

class BenchController extends Controller
{
    public function info(): JsonResponse
    {
        return response()->json([
            'seeded' => Dataset::seeded(),
            'counts' => Dataset::counts(),
        ]);
    }

    /** Generates the data a step at a time; the client calls this until `done` (`?restart=1` starts over). */
    public function seedStep(Request $request): JsonResponse
    {
        return response()->json(Dataset::seedStep($request->boolean('restart')));
    }

    /** Undoes what a run wrote, a step at a time; the client calls this until `done`. */
    public function resetStep(): JsonResponse
    {
        if (! Dataset::seeded()) {
            return response()->json(['message' => 'The data is not seeded yet: call /bench/seed/step first.'], 409);
        }

        return response()->json(Dataset::resetStep());
    }
}
