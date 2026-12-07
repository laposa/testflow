const validateSchema = require('.');
const yamlFiles = require('./load-yaml-files');
const { utils } = require('./lib');
const { validateSteps } = require('./lib/steps');

const tcdSchema = {
    name: { type: String, required: true },
    suite: { type: String, required: true },
    description: { type: String, required: true },
    steps: [
        {
            action: [{ type: String, required: true }],
            input: { required: false },
            result: [{ type: String, required: true }],
            // Lists of image paths or { path, caption }, checked by
            // validateSteps.
            action_images: { required: false },
            result_images: { required: false }
        }
    ],
}
let schemaErrors = [];

yamlFiles.forEach(yaml => {
    console.log(`checking ${yaml}`);
    let errors = validateSchema(yaml, { schema: tcdSchema }) || [];
    let content = null;
    try { content = utils.loadContent(yaml); } catch (e) { /* reported by validateSchema */ }
    if (content) {
        const stepErrors = validateSteps(content, yaml);
        stepErrors.forEach(err => console.log(`  ${err.message}`));
        errors = errors.concat(stepErrors);
    }
    if(errors.length) schemaErrors.push({ file: yaml, errors: errors});
});

process.on('exit', () => {
    if(schemaErrors && schemaErrors.length) console.log(`List of errors:`);
    schemaErrors.forEach(error => console.log(`\nFile: ${error.file}\n   ${JSON.stringify(error.errors)}`));
    console.log(`\ncheck finished, files checked: ${yamlFiles.length} number of errors: ${schemaErrors.length}`)
});
process.exit(schemaErrors.length)
