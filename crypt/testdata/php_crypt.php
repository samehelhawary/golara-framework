<?php
// Used by php_compat_test.go: encrypts and decrypts with the source
// framework's Encrypter. The first argument is the source framework's
// checkout. Input and output are JSON; keys are base64.
$src = rtrim($argv[1], '/\\').'/src/Illuminate/';
foreach ([
    'Contracts/Encryption/Encrypter.php',
    'Contracts/Encryption/StringEncrypter.php',
    'Contracts/Encryption/DecryptException.php',
    'Contracts/Encryption/EncryptException.php',
    'Encryption/Encrypter.php',
] as $file) {
    require $src.$file;
}

use Illuminate\Encryption\Encrypter;

$in = json_decode(stream_get_contents(STDIN), true);
$out = [];
foreach ($in['cases'] as $case) {
    $e = new Encrypter(base64_decode($case['key']), $case['cipher']);
    if (! empty($case['previous_keys'])) {
        $e->previousKeys(array_map('base64_decode', $case['previous_keys']));
    }
    $result = ['encrypted' => [], 'decrypted' => []];
    foreach ($case['encrypt'] ?? [] as $v) {
        $result['encrypted'][] = $e->encrypt($v['value'], $v['serialize']);
    }
    foreach ($case['decrypt'] ?? [] as $d) {
        try {
            $result['decrypted'][] = ['value' => $e->decrypt($d['payload'], $d['serialize']), 'error' => ''];
        } catch (Throwable $t) {
            $result['decrypted'][] = ['value' => '', 'error' => $t->getMessage()];
        }
    }
    $out[] = $result;
}
echo json_encode($out, JSON_THROW_ON_ERROR);
