<?php
// Used by php_compat_test.go: hashes and verifies values with PHP's
// password_* functions. Input and output are JSON.
$in = json_decode(stream_get_contents(STDIN), true);
$algos = ['bcrypt' => PASSWORD_BCRYPT, 'argon2i' => PASSWORD_ARGON2I, 'argon2id' => PASSWORD_ARGON2ID];
$out = ['made' => [], 'checked' => []];
foreach ($in['make'] ?? [] as $m) {
    $out['made'][] = password_hash($m['password'], $algos[$m['algo']], $m['options']);
}
foreach ($in['check'] ?? [] as $c) {
    $info = password_get_info($c['hash']);
    $out['checked'][] = [
        'verified' => password_verify($c['password'], $c['hash']),
        'algo' => $info['algo'] === null ? '' : (string) $info['algo'],
        'algoName' => $info['algoName'],
        'options' => (object) $info['options'],
        'needs_rehash' => password_needs_rehash($c['hash'], $algos[$c['algo']], $c['options']),
    ];
}
echo json_encode($out, JSON_THROW_ON_ERROR);
