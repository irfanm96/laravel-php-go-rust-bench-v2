<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    /**
     * Register any application services.
     */
    public function register(): void
    {
        // Three Octane servers run from this directory, and Octane allows one per state file. Read from the process:
        // the cached configuration is the same for all of them.
        if ($file = getenv('OCTANE_STATE_FILE')) {
            config(['octane.state_file' => $file]);
        }
    }

    /**
     * Bootstrap any application services.
     */
    public function boot(): void
    {
        //
    }
}
