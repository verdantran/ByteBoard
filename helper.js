const fs = require('fs');
const path = require('path');
const { execFile } = require('child_process');

function findStarModules(directory) {
    let starFiles = [];
    const filesAndDirs = fs.readdirSync(directory);

    for (const item of filesAndDirs) {
        const fullPath = path.join(directory, item);
        const stats = fs.statSync(fullPath);

        if (stats.isDirectory()) {
            starFiles = starFiles.concat(findStarModules(fullPath));
        } else if (path.extname(item) === '.star') {
            const jsonConfigPath = path.join(directory, 'config.json');
            let jsonConfig = null;

            if (fs.existsSync(jsonConfigPath)) {
                try {
                    const configFileContents = fs.readFileSync(jsonConfigPath, 'utf8');
                    jsonConfig = JSON.parse(configFileContents);
                } catch (error) {
                    console.error('Error reading or parsing JSON file:', jsonConfigPath, error);
                }
            }

            starFiles.push({
                starFilePath: fullPath,
                config: jsonConfig
            });
        }
    }

    return starFiles;
}

async function executeStarFile(currentStarModule, outputLocation) {
    const executablePath = './pixlet.exe';
    
    const starPath = currentStarModule.starFilePath;
    const config = currentStarModule.config;
    
    const args = ['render', starPath, '--gif', '--output', outputLocation];

    if (config) {
        for (const [key, value] of Object.entries(config)) {
           args.push(`${value.id}=${value.value}`);
        }
    }

    return new Promise((resolve, reject) => {
        execFile(executablePath, args, (error, stdout, stderr) => {
            if (error) {
                console.error(`Error: ${error}`);
                res.status(500).send('Error executing the executable.');
                return;
            }

            if (stderr) {
                console.error(`stderr: ${stderr}`);
                res.status(500).send('Executable returned an error.');
                return;
            }

            resolve(stdout);
        });
    });
}

function deleteFile(file) {
    fs.unlink(file, (err) => {
        if (err) {
            console.error(`Error deleting file: ${err}`);
        } else {
            console.log(`Successfully deleted file: ${file}`);
        }
    });
}

module.exports = {
    findStarModules,
    executeStarFile,
    deleteFile,
}