<?php

// Regenerates golden.json: each case's toString() output from the source
// framework's JsonSchema serializer. Run from the repository root:
//
//   php jsonschema/testdata/gen_golden.php > jsonschema/testdata/golden.json
//
// GOLARA_SOURCE_FRAMEWORK points at a checkout of the source framework
// (default ../framework). The Go test TestGolden builds the same cases.

$source = getenv('GOLARA_SOURCE_FRAMEWORK') ?: __DIR__.'/../../../framework';
spl_autoload_register(function (string $class) use ($source) {
    if (str_starts_with($class, 'Illuminate\\')) {
        $file = $source.'/src/'.str_replace('\\', '/', $class).'.php';
        if (is_file($file)) {
            require $file;
        }
    }
});

use Illuminate\JsonSchema\JsonSchema as S;

$cases = [
    'string' => S::string()->title('Name')->description('The name.')->min(1)->max(50)->pattern('^[a-z]+/$')->format('email')->default('x')->enum(['a', 'b']),
    'string_nullable' => S::string()->nullable(),
    'integer' => S::integer()->min(0)->max(120)->multipleOf(5)->default(18)->enum([0, 5]),
    'number' => S::number()->min(0.5)->max(9.9)->multipleOf(0.1)->default(1.5),
    'number_whole' => S::number()->min(0)->max(100),
    'boolean' => S::boolean()->default(true)->title('Flag'),
    'array' => S::array()->title('Tags')->min(1)->max(5)->items(S::string()->max(20))->unique()->default(['a']),
    'object' => S::object([
        'name' => S::string()->required(),
        'age' => S::integer()->min(0),
        'meta' => S::object(['created' => S::string()->format('date-time')->required()])->withoutAdditionalProperties(),
    ])->title('User')->description('A user payload')->default(['name' => 'Taylor', 'age' => 20])->withoutAdditionalProperties(),
    'object_empty' => S::object()->title('Payload'),
    'union' => S::union(['string', 'integer', 'null'])->title('Id')->enum(['a', 1]),
    'any_of' => S::anyOf([S::string(), S::integer()->min(1)])->description('Either')->nullable(),
    'unicode' => S::string()->description("Caf\u{e9} \u{1F600} \"quoted\" a/b\\c\n"),
    'nested' => S::object([
        'tags' => S::array()->items(S::object(['id' => S::integer()->required()]))->required(),
        'status' => S::string()->enum(['draft', 'published'])->nullable(),
    ]),
];

$out = [];
foreach ($cases as $name => $type) {
    $out[$name] = $type->toString();
}

echo json_encode($out, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE), "\n";
