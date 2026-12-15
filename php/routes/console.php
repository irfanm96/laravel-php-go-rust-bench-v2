<?php

use App\Bench\Dataset;
use Illuminate\Support\Facades\Artisan;

Artisan::command('bench:install', function () {
    Dataset::install();
    $this->info('The tables are in place.');
})->purpose('Create the benchmark tables (idempotent)');

Artisan::command('bench:seed {--force : Generate the data again even if it is complete}', function () {
    Dataset::install();
    $restart = (bool) $this->option('force');
    $started = microtime(true);
    do {
        $step = Dataset::seedStep($restart);
        $restart = false;
        $this->line("  {$step['step']} (".round(microtime(true) - $started).'s)');
    } while (! $step['done']);
})->purpose('Generate the benchmark data when missing');

Artisan::command('bench:reset', function () {
    if (! Dataset::seeded()) {
        $this->error('The data is not seeded yet: run bench:seed first.');

        return 1;
    }
    do {
        $step = Dataset::resetStep();
        $this->line("  {$step['step']}");
    } while (! $step['done']);
})->purpose('Undo what a load test wrote');
