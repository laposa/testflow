# Test Case Validator

This project provides a test case validator that can be run using npm. The validator checks the test cases in the specified directories to ensure they meet the required standards.

## Getting Started

### Prerequisites

- Node.js
- npm

### Installation

1. Install the dependencies:
    ```sh
    npm install
    ```

## Usage

To run the test case validator, use the following command:

```sh
npm run validate -- [directory1] [directory2] ...
```

Replace `[directory1]`, `[directory2]`, etc., with the root paths of the directories you want to validate.

## Step images

A step can show images with its action and its expected result:

```yaml
steps:
  - action:
      - Activate the `stw1a` scenario
    action_images:
      - images/stw1a_scenario.png
    result:
      - The current month competition is active.
    result_images:
      - images/stw1a_home.png
      - path: images/stw1a_carousel.png
        caption: The Games Carousel in the StW state
```

Each entry is an image path (png, jpg, jpeg, gif, webp, avif or svg), relative to the test case's
directory or, with a leading `/`, to the repository root (the directory the validator runs in). Use
`{ path, caption }` when an image needs a description: text in an image list is an error. The
validator also checks that each image exists and reports unknown step keys, such as a misspelled
`result_images`.

## Config

You can specify the paths to yaml files along with the extension in `config.js` file

```js
module.exports = {
    // List of directories to search for test cases
    testRootDirectories: ['./tests/mobile', './tests/api', './tests/web'],
    // Extension of the test case files
    testCaseExtension: '.manual.yaml',
}

```

### Example

```sh
npm run validate -- ./tests/mobile ./tests/api ./tests/web
```

This command will validate the test cases in the `./tests/mobile`, `./tests/api` and `./tests/web` directories.

## License

This project is licensed under the MIT License.
