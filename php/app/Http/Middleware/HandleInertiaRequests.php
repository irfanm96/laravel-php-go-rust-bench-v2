<?php

namespace App\Http\Middleware;

use Illuminate\Http\Request;
use Inertia\Middleware;

class HandleInertiaRequests extends Middleware
{
    protected $rootView = 'app';

    /** @return array<string, mixed> */
    public function share(Request $request): array
    {
        // Octane sets LARAVEL_OCTANE for its workers: the same code is the `php` and the `octane` app.
        $octane = isset($_SERVER['LARAVEL_OCTANE']);

        return [
            'app' => [
                'name' => $octane ? 'octane' : 'php',
                'framework' => 'Laravel '.app()->version().' ('.($octane ? 'Octane, ' : '').'PHP '.PHP_MAJOR_VERSION.'.'.PHP_MINOR_VERSION.')',
            ],
        ];
    }
}
