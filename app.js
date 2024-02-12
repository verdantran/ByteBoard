const { findStarModules, executeStarFile, deleteFile } = require('./helper');
const express = require('express');
const app = express();
const port = 3000;
const fs = require('fs');

app.use(express.json());

let starModules = findStarModules('star_modules');
const outputLocation = '/usr/src/app/output/res.webp';

let currentIndex = 0;

app.get('/', async (req, res) => {

    try {
        await executeNextStarFile();
    
        res.setHeader('Content-Type', 'image/webp');
        const stream = fs.createReadStream(outputLocation);
        await stream.pipe(res);
    
        stream.on('end', () => {
            deleteFile(outputLocation);
        });
    }
    catch (err) {
        console.log('error in get gif', err);
    }

});


app.get('/rescan', (req, res) => {
    starModules = findStarModules('star_modules');
    currentIndex = 0;
    console.log(`star_modules rescan completed`);
    return res.status(200).end();
});

app.listen(port, () => {
    console.log(`Example app listening at http://localhost:${port}`);
});

async function executeNextStarFile() {
    if (starModules.length === 0) {
        console.log('no star modules available to run');
        return res.status(204).end();
    }

    let successful = false;
    let startPoint = currentIndex;

    while (!successful) {
        const currentStarModule = starModules[currentIndex];

        try {
            await executeStarFile(currentStarModule, outputLocation);
        
            successful = true;
        }
        catch (err) {
            console.log(currentStarModule, err);
            starModules.splice(currentIndex, 1);

            // If currentIndex is now out of range, reset it to 0
            if (currentIndex >= starModules.length) {
                currentIndex = 0;
            }
        }
    
        currentIndex = (currentIndex + 1) % starModules.length;

        if (currentIndex == startPoint)
            break;
    }

    return successful;
}