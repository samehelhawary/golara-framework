<?php

use App\Models\Post;
use Illuminate\Support\Facades\Route;

// Registered without a middleware group (only the global middleware).
Route::get('/hello', fn () => response('Hello, World!', 200, ['Content-Type' => 'text/plain']));

Route::get('/api/posts', fn () => Post::query()->orderBy('id')->limit(20)->get());
