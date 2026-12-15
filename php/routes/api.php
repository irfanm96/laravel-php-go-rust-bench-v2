<?php

use App\Http\Controllers\ApiController;
use Illuminate\Support\Facades\Route;

Route::get('/catalog', [ApiController::class, 'catalog']);
Route::get('/customers/{id}', [ApiController::class, 'customer'])->whereNumber('id');
Route::get('/reports/orders', [ApiController::class, 'ordersReport']);
Route::get('/payments/{id}', [ApiController::class, 'payment'])->whereNumber('id');
Route::post('/orders', [ApiController::class, 'storeOrder']);
