<?php

use App\Models\Post;
use Illuminate\Support\Facades\Route;

// The "web" group: cookies, session, CSRF.
Route::get('/page', fn () => view('posts', [
    'posts' => Post::query()->orderBy('id')->limit(20)->get(),
]));
