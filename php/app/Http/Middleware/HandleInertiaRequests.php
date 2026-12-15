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
        $server = self::server();

        return [
            'app' => [
                'name' => $server === 'FPM' ? 'php' : strtolower($server),
                'framework' => 'Laravel '.app()->version().' ('.($server === 'FPM' ? 'PHP-FPM' : "Octane on {$server}")
                    .', PHP '.PHP_MAJOR_VERSION.'.'.PHP_MINOR_VERSION.')',
            ],
        ];
    }

    /** What runs this code: it is the same for PHP-FPM and for every Octane server. */
    private static function server(): string
    {
        return match (true) {
            ! isset($_SERVER['LARAVEL_OCTANE']) && ! getenv('LARAVEL_OCTANE') => 'FPM',
            function_exists('frankenphp_handle_request') => 'FrankenPHP',
            getenv('RR_MODE') !== false => 'RoadRunner',
            default => 'Swoole',
        };
    }
}
