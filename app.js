const { findStarModules, executeStarFile, deleteFile } = require('./helper');
const express = require('express');
const app = express();
const port = 3000;
const fs = require('fs');

app.use(express.json());

const starModules = findStarModules('star_modules');
const outputLocation = '/usr/src/app/output/res.gif';

let currentIndex = 0;

app.get('/', async (req, res) => {

    let successful = false;
    let startPoint = currentIndex;

    while (!successful) {
        const currentStarModule = starModules[currentIndex];

        try {
            await executeStarFile(currentStarModule, outputLocation);
        
            res.setHeader('Content-Type', 'image/gif');
            const stream = fs.createReadStream(outputLocation);
            await stream.pipe(res);
        
            stream.on('end', () => {
                deleteFile(outputLocation);
            });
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
    
});

app.listen(port, () => {
    console.log(`Example app listening at http://localhost:${port}`);
});