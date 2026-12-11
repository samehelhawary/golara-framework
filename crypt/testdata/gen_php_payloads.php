<?php
// Regenerates php_payloads.json: php gen_php_payloads.php <source framework checkout> > php_payloads.json
$src = rtrim($argv[1], '/\\').'/src/Illuminate/';
foreach (['Contracts/Encryption/Encrypter.php','Contracts/Encryption/StringEncrypter.php','Contracts/Encryption/DecryptException.php','Contracts/Encryption/EncryptException.php','Encryption/Encrypter.php'] as $f) require $src.$f;
use Illuminate\Encryption\Encrypter;
$keys = ['aes-128-cbc' => '0123456789abcdef', 'aes-128-gcm' => '0123456789abcdef', 'aes-256-cbc' => '0123456789abcdef0123456789abcdef', 'aes-256-gcm' => '0123456789abcdef0123456789abcdef'];
$out = ['generator' => 'PHP '.PHP_VERSION.' Illuminate\Encryption\Encrypter', 'payloads' => []];
foreach ($keys as $cipher => $key) {
    foreach (['hello', 'pässwörd ✓', ''] as $plain) {
        foreach ([false, true] as $ser) {
            $out['payloads'][] = ['cipher' => $cipher, 'key' => base64_encode($key), 'plain' => $plain, 'serialized' => $ser, 'payload' => (new Encrypter($key, $cipher))->encrypt($plain, $ser)];
        }
    }
    // Made with an old key: the new encrypter reads it through previous keys.
    $old = strrev($key);
    $out['payloads'][] = ['cipher' => $cipher, 'key' => base64_encode($key), 'previous_keys' => [base64_encode($old)], 'plain' => 'rotated', 'serialized' => false, 'payload' => (new Encrypter($old, $cipher))->encrypt('rotated', false)];
}
echo json_encode($out, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES), "\n";
