<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="csrf-token" content="{{ csrf_token() }}">
<title>Posts</title>
</head>
<body>
<h1>Posts</h1>
<form method="POST" action="/posts">
@csrf
<input name="title"><button type="submit">Add</button>
</form>
<table>
<tr><th>ID</th><th>Title</th><th>Created</th></tr>
@foreach ($posts as $post)
<tr><td>{{ $post->id }}</td><td>{{ $post->title }}</td><td>{{ $post->created_at->format('Y-m-d H:i') }}</td></tr>
@endforeach
</table>
</body>
</html>
